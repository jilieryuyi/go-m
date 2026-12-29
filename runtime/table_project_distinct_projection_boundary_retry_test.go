package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-777 covers the fused Project -> Distinct iterator directly. A projected
// field may finish evaluating while its callback cancels the consumer; the
// projection cursor and completed field must survive the subsequent retry.
func TestProjectDistinctResumesAfterCancellationAtProjectionBoundary(t *testing.T) {
	idCalls, payloadCalls, consumed := 0, 0, 0
	var cancelCurrent context.CancelFunc
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(777), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if cancelCurrent != nil {
				cancelCurrent()
			}
			return TextValue("retained"), nil
		})},
		{Name: "ignored", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return TextValue("not projected"), nil
		})},
	})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "payload"}, {Name: "ignored"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: []Value{row}, consumed: &consumed}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	projected, err := source.SelectColumnsLazy([]string{"id", "payload"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	host, cancel := context.WithCancel(context.Background())
	cancelCurrent = cancel
	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	cancelCurrent = nil
	cancel()
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after projected payload", ok, nextErr)
	}
	if idCalls != 1 || payloadCalls != 1 || consumed != 1 {
		t.Fatalf("after cancellation: id=%d payload=%d source=%d, want 1/1/1", idCalls, payloadCalls, consumed)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want projected row", ok, err)
	}
	id, hasID := result.Field("id")
	payload, hasPayload := result.Field("payload")
	if !hasID || id.String() != "777" || !hasPayload || payload.String() != `"retained"` {
		t.Fatalf("retry fields: id=%v/%t payload=%v/%t", id, hasID, payload, hasPayload)
	}
	// The payload thunk returned a value but its callback canceled the owner, so
	// Thunk.Force deliberately leaves the thunk retryable instead of publishing
	// a result to a canceled caller: the retry has to force it once more. Only
	// the field that completed under a live context (id) may stay cached.
	if idCalls != 1 || payloadCalls != 2 || consumed != 1 {
		t.Fatalf("after retry: id=%d payload=%d source=%d, want 1/2/1", idCalls, payloadCalls, consumed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}

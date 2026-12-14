package runtime

import (
	"context"
	"errors"
	"testing"
)

type cancelOnGroupEOFIterator struct {
	row Value
	cancel context.CancelFunc
	calls int
	closed int
}

func (it *cancelOnGroupEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 { return it.row, true, nil }
	if it.calls == 2 {
		it.cancel()
		return Value{}, false, nil
	}
	return Value{}, false, nil
}
func (it *cancelOnGroupEOFIterator) Close() error { it.closed++; return nil }

func (it *cancelOnGroupEOFIterator) tableIteratorCleanupPending() bool { return false }

func TestLocalGroupDoesNotAggregateWhenSourceEOFAlsoCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := &cancelOnGroupEOFIterator{
		row: mustRecord(t, RecordField{Name: "key", Value: TextValue("A")}),
		cancel: cancel,
	}
	callbackCalls := 0
	aggregation := FunctionValue(&NativeFunction{
		Name: "CountAfterEOF",
		Parameters: []NativeParameter{{Name: "group"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			callbackCalls++
			return NumberFromInt64(1), nil
		},
	})
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		aggregations: []TableAggregation{{Name: "count", Function: aggregation}},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after source EOF", ok, err)
	}
	if !iterator.sourceDone || !iterator.active || iterator.hasCandidate {
		t.Fatalf("EOF checkpoint: sourceDone=%t active=%t hasCandidate=%t",
			iterator.sourceDone, iterator.active, iterator.hasCandidate)
	}
	if callbackCalls != 0 {
		t.Fatalf("aggregation callback ran %d times in canceled turn, want 0", callbackCalls)
	}
	if source.calls != 2 || source.closed != 0 {
		t.Fatalf("source calls=%d closes=%d after cancellation, want 2 and 0", source.calls, source.closed)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want final group", ok, err)
	}
	count, found, err := row.FieldWithContext("count", NewEvaluationContext())
	if err != nil || !found || count.String() != "1" {
		t.Fatalf("count=(%v, found=%t, err=%v), want 1", count, found, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after retry=%d, want exactly 1", callbackCalls)
	}
	if !iterator.closed || source.closed != 1 {
		t.Fatalf("after final row: iterator closed=%t source closes=%d, want true and 1", iterator.closed, source.closed)
	}
}

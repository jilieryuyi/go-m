package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// P8-174 verifies that a composed Filter -> Project -> Distinct pipeline
// survives cancellation on consecutive consumer contexts while retaining
// completed projection fields and the already-filtered source row.
func TestFilterProjectDistinctResumesAcrossRepeatedProjectionCancellation(t *testing.T) {
	idCalls, tagCalls, predicateCalls, consumed := 0, 0, 0, 0
	var cancelCurrent context.CancelFunc
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			idCalls++
			return NumberFromInt64(174), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			tagCalls++
			if cancelCurrent != nil { cancelCurrent() }
			return TextValue("recovered"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "tag"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		return &countingDistinctIterator{rows: []Value{row}, consumed: &consumed}, nil
	})
	if err != nil { t.Fatal(err) }
	predicate := FunctionValue(&NativeFunction{
		Name: "KeepRepeatedRetry",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	projected, err := filtered.SelectColumnsLazy([]string{"id", "tag"})
	if err != nil { t.Fatal(err) }
	distinct, err := projected.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	for attempt := 1; attempt <= 2; attempt++ {
		host, cancel := context.WithCancel(context.Background())
		cancelCurrent = cancel
		_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
		cancelCurrent = nil
		cancel()
		if ok || !errors.Is(nextErr, context.Canceled) {
			t.Fatalf("attempt %d: ok=%t err=%v, want cancellation during projected field", attempt, ok, nextErr)
		}
	}
	if idCalls != 1 || tagCalls != 2 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("after repeated cancellation: id=%d tag=%d predicate=%d consumed=%d, want 1,2,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}

	result, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("healthy retry: ok=%t err=%v", ok, err) }
	id, foundID := result.Field("id")
	tag, foundTag := result.Field("tag")
	if !foundID || id.String() != "174" || !foundTag || tag.String() != `"recovered"` {
		t.Fatalf("row fields: id=%v found=%t tag=%v found=%t", id, foundID, tag, foundTag)
	}
	if idCalls != 1 || tagCalls != 3 || predicateCalls != 1 || consumed != 1 {
		t.Fatalf("healthy retry counts: id=%d tag=%d predicate=%d consumed=%d, want 1,3,1,1",
			idCalls, tagCalls, predicateCalls, consumed)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}

type p2328CancelCloseSource struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p2328CancelCloseSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2328CancelCloseSource) Close() error {
	it.closeCalls++
	return nil
}

// P10-2328 verifies explicit Close releases the complete composed iterator
// chain after consumer cancellation, and remains idempotent thereafter.
func TestFilterProjectDistinctClosesSourceAfterConsumerCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	var source *p2328CancelCloseSource
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2328), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return TextValue("cancelled"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	table, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "tag"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		source = &p2328CancelCloseSource{row: row}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P2328KeepRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "tag"})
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

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want consumer cancellation", ok, nextErr)
	}
	if source == nil || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("source after cancellation=%+v, want one read and no implicit close", source)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after cancellation=%v, want successful cleanup", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("repeated Close replayed work: Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
}

type p2329CancelCloseRetrySource struct {
	row                    Value
	nextCalls              int
	closeCalls             int
	closeFailuresRemaining int
}

func (it *p2329CancelCloseRetrySource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p2329CancelCloseRetrySource) Close() error {
	it.closeCalls++
	if it.closeFailuresRemaining > 0 {
		it.closeFailuresRemaining--
		return errors.New("P10-2329 source cleanup temporarily unavailable")
	}
	return nil
}

// P10-2329 verifies that cancellation followed by a failed explicit Close
// retains ownership so a second Close can finish upstream cleanup.
func TestFilterProjectDistinctRetriesCloseAfterCancellationCleanupFailure(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	var source *p2329CancelCloseRetrySource
	row := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2329), nil
		})},
		{Name: "tag", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			cancel()
			return TextValue("cancelled"), nil
		})},
		{Name: "keep", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return LogicalValue(true), nil
		})},
	})
	table, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "tag"}, {Name: "keep"}}, func() (TableRowIterator, error) {
		source = &p2329CancelCloseRetrySource{row: row, closeFailuresRemaining: 1}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P2329KeepRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"id", "tag"})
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

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want consumer cancellation", ok, nextErr)
	}
	if source == nil || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("source after cancellation=%+v, want one read and no close attempt", source)
	}

	firstCloseErr := iterator.Close()
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "P10-2329 source cleanup temporarily unavailable") {
		t.Fatalf("first Close=%v, want transient source cleanup error", firstCloseErr)
	}
	if source.closeCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after first Close: Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup", err)
	}
	if source.closeCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("after cleanup retry: Next=%d Close=%d, want 1/2", source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 2 || source.nextCalls != 1 {
		t.Fatalf("terminal Close replayed source work: Next=%d Close=%d", source.nextCalls, source.closeCalls)
	}
}

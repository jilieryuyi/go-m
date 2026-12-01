package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableColumnListTransientFailureRetriesOnlyAfterSuccessfulClose(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	var opened []*lifecycleTestIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		iterator := &lifecycleTestIterator{rows: []Value{row}}
		opened = append(opened, iterator)
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	values, err := table.ColumnValues("id")
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok, err := state.next(NewEvaluationContextWithContext(cancelled), 0); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled next = (ok=%t, err=%v), want context cancellation", ok, err)
	}
	if state.closed { t.Fatal("successful cleanup after cancellation must remain retryable") }
	if len(opened) != 1 || opened[0].closeCalls != 1 {
		t.Fatalf("first traversal: opened=%d closeCalls=%v, want one open and one close", len(opened), closeCounts(opened))
	}

	value, ok, err := state.next(NewEvaluationContext(), 0)
	if err != nil || !ok || value.String() != "7" {
		t.Fatalf("retry = (value=%s, ok=%t, err=%v), want 7", value.String(), ok, err)
	}
	if len(opened) != 2 { t.Fatalf("source opened %d times, want 2", len(opened)) }
	if _, ok, err := state.next(NewEvaluationContext(), 1); ok || err != nil {
		t.Fatalf("EOF = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
	if opened[1].closeCalls != 1 { t.Fatalf("retry source close calls = %d, want 1", opened[1].closeCalls) }
	_ = values
}

func TestTableColumnListCloseFailureMakesAdapterTerminal(t *testing.T) {
	closeErr := errors.New("column source close failed")
	var opened []*lifecycleTestIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		iterator := &lifecycleTestIterator{closeErr: closeErr}
		opened = append(opened, iterator)
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := state.next(NewEvaluationContextWithContext(cancelled), 0)
	if ok || !errors.Is(err, context.Canceled) || !errors.Is(err, closeErr) {
		t.Fatalf("cancelled next = (ok=%t, err=%v), want cancellation and close errors", ok, err)
	}
	if !state.closed { t.Fatal("close failure must make the adapter terminal") }
	_, ok, err = state.next(NewEvaluationContext(), 0)
	if ok || err != nil { t.Fatalf("next after terminal failure = (ok=%t, err=%v)", ok, err) }
	if len(opened) != 1 || opened[0].closeCalls != 1 {
		t.Fatalf("terminal adapter reopened or double-closed source: opened=%d closeCalls=%v", len(opened), closeCounts(opened))
	}
}

func TestTableColumnListSurfacesCloseFailureAtEOF(t *testing.T) {
	closeErr := errors.New("column EOF close failed")
	inner := &lifecycleTestIterator{closeErr: closeErr}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	state := &tableColumnListState{table: table, column: "id"}
	_, ok, err := state.next(NewEvaluationContext(), 0)
	if ok || !errors.Is(err, closeErr) { t.Fatalf("EOF = (ok=%t, err=%v), want close error", ok, err) }
	if !state.closed { t.Fatal("EOF close failure must make the adapter terminal") }
	_, ok, err = state.next(NewEvaluationContext(), 0)
	if ok || err != nil { t.Fatalf("next after EOF close failure = (ok=%t, err=%v)", ok, err) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d, want 1", inner.closeCalls) }
}

func closeCounts(iterators []*lifecycleTestIterator) []int {
	counts := make([]int, len(iterators))
	for i, iterator := range iterators { counts[i] = iterator.closeCalls }
	return counts
}

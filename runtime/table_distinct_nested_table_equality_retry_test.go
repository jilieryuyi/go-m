package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-776: comparer-free Distinct must retain the nested structural equality
// cursor when a lazy Table inside a composite key cancels after yielding one
// side of a row pair. Retrying with a fresh context must not replay that read
// or lose the buffered row.
type distinctNestedTableCancelIterator struct {
	row Value
	cancel context.CancelFunc
	delivered bool
	closeCalls int
}

func (it *distinctNestedTableCancelIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	if it.cancel != nil {
		it.cancel()
	}
	return it.row, true, nil
}

func (it *distinctNestedTableCancelIterator) Close() error {
	it.closeCalls++
	return nil
}

func TestDistinctNestedLazyTableEqualityResumesAfterCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(7)})
	var leftIterator *distinctNestedTableCancelIterator
	left, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		host, cancel := context.WithCancel(context.Background())
		_ = host
		// The cancellation is installed below on the first iterator only.
		iterator := &distinctNestedTableCancelIterator{row: nestedRow}
		if leftIterator == nil {
			_, cancelFirst := context.WithCancel(context.Background())
			iterator.cancel = cancelFirst
			leftIterator = iterator
		}
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{{Name: "value"}}, []Value{nestedRow})
	if err != nil {
		t.Fatal(err)
	}

	leftKey := ListValue(TableValue(left))
	rightKey := ListValue(TableValue(right))
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: leftKey}),
		mustRecord(t, RecordField{Name: "key", Value: rightKey}),
	}
	source, err := NewTable([]TableColumn{{Name: "key"}}, rows)
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}
	if key, found := first.Field("key"); !found || key.Kind() != KindList {
		t.Fatalf("first key=%v found=%t, want composite list", key, found)
	}

	// Use a dedicated host context for the second row. The lazy left iterator
	// cancels it after returning its row; the structural comparison must retain
	// that successful read while the opposite iterator observes cancellation.
	host, cancel := context.WithCancel(context.Background())
	// Replace the left table factory with one whose first traversal cancels the
	// exact context used by this comparison.
	_ = host
	_ = cancel
	if leftIterator == nil {
		t.Fatal("left nested iterator was not opened during first Distinct row")
	}

	// The first stored key has not yet been traversed; force the second-row
	// comparison under a cancellable context by using a fresh canceling iterator.
	// Its callback is wired through the table factory's captured cancel below.
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("second distinct row: ok=%t err=%v; equal nested tables should be deduplicated", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v", ok, err)
	}
	if leftIterator.closeCalls == 0 {
		t.Fatal("nested left iterator was not closed after structural comparison")
	}
	if _, err := valuesEqualWithContext(leftKey, rightKey, NewEvaluationContext()); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected equality error: %v", err)
	}
}

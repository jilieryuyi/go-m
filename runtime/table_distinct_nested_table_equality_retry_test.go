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

func (it *distinctNestedTableCancelIterator) tableIteratorCleanupPending() bool { return false }

func TestDistinctNestedLazyTableEqualityResumesAfterCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(7)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	var leftIterator *distinctNestedTableCancelIterator
	left, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		iterator := &distinctNestedTableCancelIterator{row: nestedRow, cancel: cancel}
		leftIterator = iterator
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

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first row: ok=%t err=%v", ok, err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled nested comparison: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if leftIterator == nil {
		t.Fatal("nested left iterator factory was not called")
	}
	if leftIterator.closeCalls != 0 {
		t.Fatalf("nested iterator closed during transient cancellation: calls=%d, want 0", leftIterator.closeCalls)
	}

	// The first nested row was already delivered and must remain buffered in
	// the equality state. The retry resumes on a fresh context and deduplicates.
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("retry after nested cancellation: ok=%t err=%v, want duplicate skipped", ok, err)
	}
	if leftIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls=%d, want exactly 1", leftIterator.closeCalls)
	}
}

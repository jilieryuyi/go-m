package runtime

import (
	"context"
	"testing"
)

type p8196TransientNextIterator struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p8196TransientNextIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return Value{}, false, context.Canceled
	}
	if it.nextCalls == 2 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8196TransientNextIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8196TransientNextIterator) tableIteratorCleanupPending() bool { return false }

type p8196RetryIterator struct {
	rows       []Value
	index      int
	nextCalls  int
	closeCalls int
}

func (it *p8196RetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	it.rows[it.index-1] = Value{}
	return row, true, nil
}

func (it *p8196RetryIterator) Close() error {
	it.closeCalls++
	it.rows = nil
	it.index = 0
	return nil
}

func (it *p8196RetryIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetainsNestedCursorAfterTransientNextError(t *testing.T) {
	nestedIterator := &p8196TransientNextIterator{
		row: mustRecord(t, RecordField{Name: "payload", Value: TextValue("resumed")}),
	}
	nestedOpens := 0
	nested, err := NewLazyTable([]TableColumn{{Name: "payload"}}, func() (TableRowIterator, error) {
		nestedOpens++
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerIterator := &p8196RetryIterator{
		rows: []Value{mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(5)},
			RecordField{Name: "child", Value: TableValue(nested)},
		)},
	}
	outerOpens := 0
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "child"}}, func() (TableRowIterator, error) {
		outerOpens++
		return outerIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("child"), ListValue(TextValue("payload")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err != context.Canceled {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient cancellation", ok, err)
	}
	if outerIterator.nextCalls != 1 || outerOpens != 1 {
		t.Fatalf("after cancellation outer Next=%d opens=%d, want 1 and 1", outerIterator.nextCalls, outerOpens)
	}
	if nestedOpens != 1 || nestedIterator.nextCalls != 1 {
		t.Fatalf("after cancellation nested opens=%d Next=%d, want 1 and 1", nestedOpens, nestedIterator.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%t, err=%v), want row", ok, err)
	}
	payload, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("payload found=%t err=%v", found, err)
	}
	if got, _ := payload.Text(); got != "resumed" {
		t.Fatalf("payload=%q, want resumed", got)
	}
	if outerIterator.nextCalls != 1 || outerOpens != 1 || nestedOpens != 1 || nestedIterator.nextCalls != 2 {
		t.Fatalf("resume counters outerNext=%d outerOpens=%d nestedOpens=%d nestedNext=%d; want 1,1,1,2",
			outerIterator.nextCalls, outerOpens, nestedOpens, nestedIterator.nextCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if outerIterator.closeCalls != 1 || nestedIterator.closeCalls != 1 {
		t.Fatalf("close calls outer=%d nested=%d, want exactly one each", outerIterator.closeCalls, nestedIterator.closeCalls)
	}
}

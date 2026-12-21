package runtime

import (
	"context"
	"testing"
)

type p8197TransientOuterIterator struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p8197TransientOuterIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return Value{}, false, context.Canceled
	}
	if it.nextCalls == 2 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8197TransientOuterIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8197TransientOuterIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnResumesOuterCursorAfterTransientNextError(t *testing.T) {
	nestedIterator := &p8197NestedRowIterator{
		row: mustRecord(t, RecordField{Name: "value", Value: TextValue("outer-resumed")}),
	}
	nestedOpens := 0
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		nestedOpens++
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerIterator := &p8197TransientOuterIterator{
		row: mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(19)},
			RecordField{Name: "child", Value: TableValue(nested)},
		),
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
		TableValue(outer), TextValue("child"), ListValue(TextValue("value")),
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
	if outerOpens != 1 || outerIterator.nextCalls != 1 || nestedOpens != 0 {
		t.Fatalf("after cancellation outerOpens=%d outerNext=%d nestedOpens=%d, want 1,1,0",
			outerOpens, outerIterator.nextCalls, nestedOpens)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%t, err=%v), want row", ok, err)
	}
	payload, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded value found=%t err=%v", found, err)
	}
	if got, _ := payload.Text(); got != "outer-resumed" {
		t.Fatalf("expanded value=%q, want outer-resumed", got)
	}
	if outerOpens != 1 || outerIterator.nextCalls != 2 || nestedOpens != 1 {
		t.Fatalf("after recovery outerOpens=%d outerNext=%d nestedOpens=%d, want 1,2,1",
			outerOpens, outerIterator.nextCalls, nestedOpens)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if outerIterator.closeCalls != 1 || nestedIterator.closeCalls != 1 {
		t.Fatalf("close calls outer=%d nested=%d, want exactly one each", outerIterator.closeCalls, nestedIterator.closeCalls)
	}
}

type p8197NestedRowIterator struct {
	row        Value
	nextCalls  int
	closeCalls int
}

func (it *p8197NestedRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8197NestedRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8197NestedRowIterator) tableIteratorCleanupPending() bool { return false }

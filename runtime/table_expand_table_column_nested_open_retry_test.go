package runtime

import (
	"context"
	"errors"
	"testing"
)

type p8194SingleRowIterator struct {
	row Value
	nextCalls int
	closeCalls int
}

func (it *p8194SingleRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextCalls == 1 {
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *p8194SingleRowIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p8194SingleRowIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetriesTransientNestedIteratorOpenWithoutAdvancingOuter(t *testing.T) {
	openCalls := 0
	nestedIterator := &p8194SingleRowIterator{
		row: mustRecord(t, RecordField{Name: "payload", Value: TextValue("recovered")}),
	}
	nested, err := NewLazyTable([]TableColumn{{Name: "payload"}}, func() (TableRowIterator, error) {
		openCalls++
		if openCalls == 1 {
			return nil, context.Canceled
		}
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerIterator := &p8194SingleRowIterator{
		row: mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(9)},
			RecordField{Name: "nested", Value: TableValue(nested)},
		),
	}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("payload")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatal("expanded value is not a table")
	}
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient nested-open cancellation", ok, err)
	}
	if outerIterator.nextCalls != 1 {
		t.Fatalf("outer Next calls after transient open failure = %d, want 1", outerIterator.nextCalls)
	}
	if openCalls != 1 {
		t.Fatalf("nested open calls after first Next = %d, want 1", openCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	value, found, err := row.FieldWithContext("payload", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("payload found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "recovered" {
		t.Fatalf("payload=%q, want recovered", got)
	}
	if outerIterator.nextCalls != 1 {
		t.Fatalf("outer Next calls after retry = %d, want 1 (same retained outer row)", outerIterator.nextCalls)
	}
	if openCalls != 2 {
		t.Fatalf("nested open calls after retry = %d, want 2", openCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if nestedIterator.closeCalls != 1 || outerIterator.closeCalls != 1 {
		t.Fatalf("close calls nested=%d outer=%d, want exactly one each", nestedIterator.closeCalls, outerIterator.closeCalls)
	}
}

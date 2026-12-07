package runtime

import (
	"context"
	"errors"
	"testing"
)

type expandTableCancelOnYieldIterator struct {
	row       Value
	cancel    context.CancelFunc
	calls     int
	closed    int
	delivered bool
}

func (it *expandTableCancelOnYieldIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if !it.delivered {
		it.delivered = true
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandTableCancelOnYieldIterator) Close() error {
	it.closed++
	return nil
}

func TestExpandTableColumnRetainsOuterRowWhenReadCancelsConsumer(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("outer-retained")})
	nestedTable, err := NewTable([]TableColumn{{Name: "value"}}, []Value{nestedRow})
	if err != nil {
		t.Fatal(err)
	}
	outerRow := mustRecord(t, RecordField{Name: "nested", Value: TableValue(nestedTable)})

	host, cancel := context.WithCancel(context.Background())
	outer := &expandTableCancelOnYieldIterator{row: outerRow, cancel: cancel}
	iterator := &expandTableColumnIterator{
		outer:         outer,
		column:        "nested",
		fields:        []string{"value"},
		outputNames:   []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 1,
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if outer.calls != 1 || !iterator.hasPendingSourceRow || iterator.pendingSourceRow.Kind() != KindRecord {
		t.Fatalf("outer calls=%d pending=%t row kind=%v; want retained row after one read",
			outer.calls, iterator.hasPendingSourceRow, iterator.pendingSourceRow.Kind())
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "outer-retained" {
		t.Fatalf("expanded value=%q, want outer-retained", got)
	}
	if outer.calls != 1 {
		t.Fatalf("outer iterator calls after resume=%d, want 1", outer.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if outer.closed != 1 {
		t.Fatalf("outer close calls=%d, want 1", outer.closed)
	}
}

func TestExpandTableColumnRetainsNestedRowWhenReadCancelsConsumer(t *testing.T) {
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "nested", Value: NullValue()},
	)
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("nested-retained")})

	host, cancel := context.WithCancel(context.Background())
	nested := &expandTableCancelOnYieldIterator{row: nestedRow, cancel: cancel}
	iterator := &expandTableColumnIterator{
		column:        "nested",
		fields:        []string{"value"},
		outputNames:   []string{"value"},
		optionalFields: map[string]bool{},
		outerColumnCount: 2,
		pendingOuter:  outerRow,
		nested:        nested,
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if nested.calls != 1 || !iterator.hasPendingNestedRow || iterator.pendingNestedRow.Kind() != KindRecord {
		t.Fatalf("nested calls=%d pending=%t row kind=%v; want retained nested row after one read",
			nested.calls, iterator.hasPendingNestedRow, iterator.pendingNestedRow.Kind())
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "nested-retained" {
		t.Fatalf("expanded value=%q, want nested-retained", got)
	}
	if nested.calls != 1 {
		t.Fatalf("nested iterator calls after resume=%d, want 1", nested.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if nested.closed != 1 {
		t.Fatalf("nested close calls=%d, want 1", nested.closed)
	}
}

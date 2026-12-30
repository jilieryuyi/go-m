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

func (it *expandTableCancelOnYieldIterator) tableIteratorCleanupPending() bool { return false }

func cleanupExpandTableColumnIterator(t *testing.T, iterator *expandTableColumnIterator) {
	t.Helper()
	t.Cleanup(func() {
		if err := iterator.Close(); err != nil {
			t.Errorf("close ExpandTableColumn iterator: %v", err)
		}
	})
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
		outer:            outer,
		column:           "nested",
		fields:           []string{"value"},
		outputNames:      []string{"value"},
		optionalFields:   map[string]bool{},
		outerColumnCount: 1,
	}
	cleanupExpandTableColumnIterator(t, iterator)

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
		column:           "nested",
		fields:           []string{"value"},
		outputNames:      []string{"value"},
		optionalFields:   map[string]bool{},
		outerColumnCount: 2,
		pendingOuter:     outerRow,
		nested:           nested,
	}
	cleanupExpandTableColumnIterator(t, iterator)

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

func TestExpandTableColumnRetainsOuterRowWhenNestedFieldEvaluationCancels(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("field-resumed")})
	nestedTable, err := NewTable([]TableColumn{{Name: "value"}}, []Value{nestedRow})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	fieldCalls := 0
	outerRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(1), nil
		})},
		{Name: "nested", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				cancel()
			}
			return TableValue(nestedTable), nil
		})},
	})
	outer := &p8194SingleRowIterator{row: outerRow}
	iterator := &expandTableColumnIterator{
		outer: outer, column: "nested", fields: []string{"value"},
		outputNames: []string{"value"}, optionalFields: map[string]bool{},
		outerColumnCount: 2,
	}
	cleanupExpandTableColumnIterator(t, iterator)

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if !iterator.hasPendingSourceRow || iterator.pendingSourceRow.Kind() != KindRecord {
		t.Fatal("outer row was not retained after lazy field evaluation canceled")
	}
	if fieldCalls != 1 {
		t.Fatalf("nested field evaluations=%d, want 1", fieldCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "field-resumed" {
		t.Fatalf("expanded value=%q, want field-resumed", got)
	}
	if fieldCalls != 1 || outer.nextCalls != 1 {
		t.Fatalf("field evaluations=%d outer Next calls=%d; want exactly 1 each", fieldCalls, outer.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if outer.closeCalls != 1 {
		t.Fatalf("outer close calls=%d, want 1", outer.closeCalls)
	}
}

func TestExpandTableColumnRetainsOpenedNestedIteratorWhenOpenCancelsConsumer(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("open-resumed")})
	nestedIterator := &p8194SingleRowIterator{row: nestedRow}
	host, cancel := context.WithCancel(context.Background())
	openCalls := 0
	nestedTable, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		openCalls++
		cancel()
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outerRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "nested", Value: TableValue(nestedTable)})
	outer := &p8194SingleRowIterator{row: outerRow}
	iterator := &expandTableColumnIterator{
		outer: outer, column: "nested", fields: []string{"value"},
		outputNames: []string{"value"}, optionalFields: map[string]bool{},
		outerColumnCount: 2,
	}
	cleanupExpandTableColumnIterator(t, iterator)

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation", ok, err)
	}
	if iterator.nested == nil || iterator.pendingOuter.Kind() != KindRecord {
		t.Fatal("opened nested iterator ownership was not committed before cancellation")
	}
	if openCalls != 1 || nestedIterator.nextCalls != 0 {
		t.Fatalf("open calls=%d nested Next calls=%d; want 1 and 0", openCalls, nestedIterator.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "open-resumed" {
		t.Fatalf("expanded value=%q, want open-resumed", got)
	}
	if openCalls != 1 || nestedIterator.nextCalls != 1 {
		t.Fatalf("open calls=%d nested Next calls=%d; want exactly 1 each", openCalls, nestedIterator.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if nestedIterator.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("close calls nested=%d outer=%d; want exactly once each", nestedIterator.closeCalls, outer.closeCalls)
	}
}

func TestExpandTableColumnMemoizesNestedFieldWhenEvaluationCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{
		{Name: "value", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				cancel()
			}
			return TextValue("nested-field-resumed"), nil
		})},
	})
	nested := &p8194SingleRowIterator{row: nestedRow}
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(3)},
		RecordField{Name: "nested", Value: NullValue()},
	)
	iterator := &expandTableColumnIterator{
		column: "nested", fields: []string{"value"},
		outputNames: []string{"value"}, optionalFields: map[string]bool{},
		outerColumnCount: 2, pendingOuter: outerRow, nested: nested,
	}
	cleanupExpandTableColumnIterator(t, iterator)

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation during nested field evaluation", ok, err)
	}
	if !iterator.hasPendingNestedRow || fieldCalls != 1 || nested.nextCalls != 1 {
		t.Fatalf("after cancellation: pending=%t field calls=%d nested Next calls=%d; want true/1/1",
			iterator.hasPendingNestedRow, fieldCalls, nested.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("resumed Next = (ok=%v, err=%v), want expanded row", ok, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("expanded field found=%v err=%v", found, err)
	}
	if got, _ := value.Text(); got != "nested-field-resumed" {
		t.Fatalf("expanded value=%q, want nested-field-resumed", got)
	}
	if fieldCalls != 1 || nested.nextCalls != 1 {
		t.Fatalf("after retry: field calls=%d nested Next calls=%d; want exactly 1 each", fieldCalls, nested.nextCalls)
	}
}

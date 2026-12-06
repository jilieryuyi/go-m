package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-192 verifies that an explicit Close after a transient nested-field
// failure releases the retained outer/nested rows and closes both owned
// iterators exactly once.
func TestExpandTableColumnCloseReleasesPendingRowsAfterTransientFailure(t *testing.T) {
	fieldCalls := 0
	nestedRow := lazyRecordValue([]LazyRecordField{{
		Name: "value",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			if fieldCalls == 1 {
				return Value{}, context.Canceled
			}
			return TextValue("ready"), nil
		}),
	}})
	outerRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	outer := &expandTableSingleRowIterator{row: outerRow}
	nested := &expandTableSingleRowIterator{row: nestedRow}
	iterator := &expandTableColumnIterator{
		outer: outer,
		nested: nested,
		pendingOuter: outerRow,
		fields: []string{"value"},
		outputNames: []string{"value"},
		optionalFields: map[string]bool{},
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next() = (ok=%t, err=%v), want transient cancellation", ok, err)
	}
	if !iterator.hasPendingNestedRow || iterator.pendingOuter.Kind() != KindRecord {
		t.Fatal("transient failure did not retain the pending nested/outer row")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}
	if iterator.pendingOuter.Kind() != KindNull || iterator.pendingNestedRow.Kind() != KindNull ||
		iterator.hasPendingNestedRow || iterator.hasPendingSourceRow {
		t.Fatal("Close() retained pending row values or ownership flags")
	}
	if outer.closed != 1 || nested.closed != 1 {
		t.Fatalf("close counts outer=%d nested=%d, want exactly once each", outer.closed, nested.closed)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close(): %v", err)
	}
	if outer.closed != 1 || nested.closed != 1 {
		t.Fatalf("repeated Close changed counts: outer=%d nested=%d", outer.closed, nested.closed)
	}
}

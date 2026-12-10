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


func TestExpandTableColumnRetriesNestedAndOuterCleanupIndependently(t *testing.T) {
	nestedCause := errors.New("ExpandTableColumn nested cleanup pending")
	outerCause := errors.New("ExpandTableColumn outer cleanup pending")
	nested := &p101965PendingCloseIterator{pending: true, firstErr: nestedCause}
	outer := &p101965PendingCloseIterator{pending: true, firstErr: outerCause}
	iterator := &expandTableColumnIterator{outer: outer, nested: nested}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, nestedCause) || !errors.Is(firstErr, outerCause) {
		t.Fatalf("first Close=%v, want both nested and outer cleanup causes", firstErr)
	}
	if iterator.nested != nested || iterator.outer != outer || !iterator.tableIteratorCleanupPending() {
		t.Fatal("first Close lost a pending child ownership handle")
	}
	if nested.calls != 1 || outer.calls != 1 {
		t.Fatalf("first attempt close counts nested=%d outer=%d, want 1/1", nested.calls, outer.calls)
	}

	// Resolve only the nested child. The outer cleanup remains pending and
	// must be the only error/owner reported by the next attempt.
	nested.pending = false
	partialErr := iterator.Close()
	if errors.Is(partialErr, nestedCause) {
		t.Fatalf("partial recovery retained resolved nested error: %v", partialErr)
	}
	if !errors.Is(partialErr, outerCause) {
		t.Fatalf("partial recovery=%v, want remaining outer cause", partialErr)
	}
	if iterator.nested != nil || iterator.outer != outer {
		t.Fatal("partial recovery did not detach only the completed nested child")
	}
	if nested.calls != 2 || outer.calls != 2 {
		t.Fatalf("partial recovery close counts nested=%d outer=%d, want 2/2", nested.calls, outer.calls)
	}

	outer.pending = false
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close=%v, want success", err)
	}
	if iterator.outer != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("final Close retained ownership after both children completed")
	}
	if nested.calls != 2 || outer.calls != 3 {
		t.Fatalf("final close counts nested=%d outer=%d, want 2/3", nested.calls, outer.calls)
	}
}

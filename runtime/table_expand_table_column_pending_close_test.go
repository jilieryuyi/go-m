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
	if iterator.pendingOuter.IsValid() || iterator.pendingNestedRow.IsValid() ||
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
	nested := &p1988FusionRetryCloseIterator{failures: 1, cause: nestedCause}
	outer := &p1988FusionRetryCloseIterator{failures: 2, cause: outerCause}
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


// p103196ExpandRowReservationOwner fails its first row-reservation refund and
// succeeds on retry. It is deliberately separate from iterator Close cleanup.
type p103196ExpandRowReservationOwner struct {
	releaseCalls int
	firstErr     error
}

func (it *p103196ExpandRowReservationOwner) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p103196ExpandRowReservationOwner) nextOwned(context *EvaluationContext) (Value, bool, error) {
	return it.Next(context)
}

func (it *p103196ExpandRowReservationOwner) releasePublishedRowReservation() error {
	it.releaseCalls++
	if it.releaseCalls == 1 {
		return it.firstErr
	}
	return nil
}

func (it *p103196ExpandRowReservationOwner) Close() error { return nil }

func TestExpandCloseRetainsEachPendingRowOwnerUntilRefundSucceeds(t *testing.T) {
	refundFailure := errors.New("Expand nested row reservation refund failed")
	nested := &p103196ExpandRowReservationOwner{firstErr: refundFailure}
	source := &p103196ExpandRowReservationOwner{}
	outer := &p103196ExpandRowReservationOwner{}
	nestedHandle := TableRowIterator(nested)
	sourceHandle := TableRowIterator(source)
	outerHandle := TableRowIterator(outer)
	iterator := &expandTableColumnIterator{
		pendingNestedOwner: &nestedHandle,
		pendingSourceOwner: &sourceHandle,
		pendingOuterOwner:  &outerHandle,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, refundFailure) {
		t.Fatalf("first Close=%v, want nested row refund failure", firstErr)
	}
	if iterator.pendingNestedOwner == nil || *iterator.pendingNestedOwner != nested {
		t.Fatal("first Close discarded nested row owner after failed refund")
	}
	if iterator.pendingSourceOwner != nil || iterator.pendingOuterOwner != nil {
		t.Fatal("first Close retained owners whose refunds succeeded")
	}
	if nested.releaseCalls != 1 || source.releaseCalls != 1 || outer.releaseCalls != 1 {
		t.Fatalf("first release calls nested=%d source=%d outer=%d, want 1/1/1",
			nested.releaseCalls, source.releaseCalls, outer.releaseCalls)
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("iterator did not report pending row-owner cleanup")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after refund repair=%v, want success", err)
	}
	if iterator.pendingNestedOwner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained row-owner cleanup state")
	}
	if nested.releaseCalls != 2 || source.releaseCalls != 1 || outer.releaseCalls != 1 {
		t.Fatalf("retry release calls nested=%d source=%d outer=%d, want 2/1/1",
			nested.releaseCalls, source.releaseCalls, outer.releaseCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v", err)
	}
	if nested.releaseCalls != 2 || source.releaseCalls != 1 || outer.releaseCalls != 1 {
		t.Fatal("idempotent Close replayed a completed row refund")
	}
}

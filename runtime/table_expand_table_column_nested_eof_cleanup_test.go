package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p3699NestedEOFCleanupIterator struct {
	closeCalls    int
	closeFailures int
}

func (it *p3699NestedEOFCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p3699NestedEOFCleanupIterator) Close() error {
	it.closeCalls++
	if it.closeCalls <= it.closeFailures {
		return fmt.Errorf("nested EOF close attempt %d remains pending", it.closeCalls)
	}
	return nil
}

func (it *p3699NestedEOFCleanupIterator) tableIteratorCleanupPending() bool {
	return it.closeCalls <= it.closeFailures
}

func TestExpandTableColumnDrainsTypedNestedEOFCleanupDeferrals(t *testing.T) {
	leaf := &p3699NestedEOFCleanupIterator{closeFailures: 2}
	child := &validatingTableIterator{inner: leaf}
	iterator := &expandTableColumnIterator{nested: child}

	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err != nil {
		t.Fatalf("ExpandTableColumn EOF=(ok=%t, err=%v), want clean EOF after draining deferred cleanup", ok, err)
	}
	if leaf.closeCalls != 3 {
		t.Fatalf("nested leaf Close calls=%d, want 3 (Next EOF attempt plus two explicit cleanup boundaries)", leaf.closeCalls)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("ExpandTableColumn retained nested cleanup ownership after EOF drain")
	}
}

func TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError(t *testing.T) {
	nestedFailure := errors.New("nested EOF cleanup failure")
	outerFailure := errors.New("outer EOF cleanup failure")
	nested := &p1976ExpandRetryCloseIterator{closeFailure: nestedFailure, failures: 2, pending: true}
	outer := &p1976ExpandRetryCloseIterator{closeFailure: outerFailure, failures: 1, pending: true}
	iterator := &expandTableColumnIterator{nested: nested, outer: outer}

	// A nested EOF is local to the current outer row. Its cleanup is retried
	// here, while the outer cursor remains available for subsequent rows.
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, nestedFailure) {
		t.Fatalf("first Next=(ok=%v, err=%v), want nested cleanup failure", ok, firstErr)
	}
	if errors.Is(firstErr, outerFailure) {
		t.Fatalf("nested EOF error unexpectedly includes outer cleanup: %v", firstErr)
	}
	if iterator.terminalErr != nil || iterator.closed {
		t.Fatalf("after nested EOF terminalErr=%v closed=%t, want nil/false", iterator.terminalErr, iterator.closed)
	}
	if got := strings.Count(firstErr.Error(), nestedFailure.Error()); got != 1 {
		t.Fatalf("nested failure appears %d times in first error, want once: %v", got, firstErr)
	}
	if outer.closeCalls != 0 || iterator.outer != outer {
		t.Fatalf("nested EOF closed outer cursor: close calls=%d retained=%t, want 0/true", outer.closeCalls, iterator.outer == outer)
	}

	// The next call reaches outer EOF and independently attempts its Close.
	// That failure is a new boundary and must not replay the resolved nested
	// cleanup attempt.
	_, ok, outerEOFCloseErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(outerEOFCloseErr, outerFailure) {
		t.Fatalf("outer EOF Next=(ok=%v, err=%v), want outer cleanup failure", ok, outerEOFCloseErr)
	}
	if errors.Is(outerEOFCloseErr, nestedFailure) {
		t.Fatalf("outer EOF error replayed resolved nested cleanup: %v", outerEOFCloseErr)
	}
	if iterator.terminalErr != nil || !iterator.closed {
		t.Fatalf("after outer EOF terminalErr=%v closed=%t, want nil/true", iterator.terminalErr, iterator.closed)
	}
	if got := strings.Count(outerEOFCloseErr.Error(), outerFailure.Error()); got != 1 {
		t.Fatalf("outer failure appears %d times at EOF, want once: %v", got, outerEOFCloseErr)
	}

	_, _, closedErr := iterator.Next(NewEvaluationContext())
	if !errors.Is(closedErr, outerFailure) || errors.Is(closedErr, nestedFailure) {
		t.Fatalf("closed Next error=%v, want only outer cleanup cause", closedErr)
	}
	if got := strings.Count(closedErr.Error(), outerFailure.Error()); got != 1 {
		t.Fatalf("outer failure appears %d times in closed Next, want once: %v", got, closedErr)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup", err)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("successful cleanup retry left child ownership pending")
	}
	if nested.closeCalls != 3 || outer.closeCalls != 2 {
		t.Fatalf("Close calls nested=%d outer=%d, want 3/2", nested.closeCalls, outer.closeCalls)
	}
}

// A typed cleanup-only Next result and the Close retry it triggers are
// independent diagnostics when the child still owns pending cleanup. Preserve
// both at the caller boundary instead of dropping the newer Close failure.
func TestExpandTableColumnPreservesCloseRetryErrorAfterCleanupOnlyNext(t *testing.T) {
	nextErr := errors.New("nested cleanup-only Next diagnostic")
	closeErr := errors.New("nested Close retry diagnostic")
	leaf := &p3276CleanupNextRetryIterator{
		nextErr: joinCleanupOnlyError{err: nextErr},
		closeErr: closeErr,
		closeFailures: 2,
		pending: true,
	}
	iterator := &expandTableColumnIterator{nested: leaf}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, nextErr) || !errors.Is(firstErr, closeErr) {
		t.Fatalf("Next=(ok=%t, err=%v), want both cleanup-only Next and Close retry diagnostics", ok, firstErr)
	}
	if iterator.terminalErr != nil || iterator.nested != leaf || !iterator.tableIteratorCleanupPending() {
		t.Fatal("cleanup-only Next failure detached a child whose cleanup remains pending")
	}
	if leaf.closeCalls != 1 {
		t.Fatalf("Close calls after Next=%d, want 1", leaf.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("first explicit Close=%v, want retryable Close diagnostic", err)
	}
	if iterator.nested != leaf || !iterator.tableIteratorCleanupPending() {
		t.Fatal("failed explicit Close detached the pending child")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("second explicit Close=%v, want successful cleanup", err)
	}
	if iterator.nested != nil || iterator.tableIteratorCleanupPending() || leaf.closeCalls != 3 {
		t.Fatalf("cleanup state: nested=%T pending=%t Close calls=%d, want nil/false/3", iterator.nested, iterator.tableIteratorCleanupPending(), leaf.closeCalls)
	}
}

func TestExpandTableColumnCloseRetriesNestedExpandListOwnerRefund(t *testing.T) {
	list := ListValue(NumberFromInt64(1))
	cursor, err := NewListIterator(list, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	row, err := RecordValue(RecordField{Name: "items", Value: list})
	if err != nil {
		t.Fatal(err)
	}
	refundErr := errors.New("nested expand-list source owner refund failed")
	source := &expandListOwnedRowRefundFailureIterator{row: row, releaseErr: refundErr}
	nested := &expandListColumnIterator{
		inner:            source,
		column:           "items",
		outerColumnCount: 1,
		pendingRow:       row,
		pendingRowOwner:  source,
		hasPendingRow:    true,
		listInitialized:  true,
		items:            cursor,
	}
	iterator := &expandTableColumnIterator{nested: nested}

	if err := iterator.Close(); !errors.Is(err, refundErr) {
		t.Fatalf("first parent Close() = %v, want nested source owner refund failure", err)
	}
	if iterator.nested != nested || !nested.tableIteratorCleanupPending() {
		t.Fatal("parent detached nested ExpandListColumn while its owner refund remained pending")
	}
	if !cursor.closed || nested.pendingRowOwner != source || !nested.hasPendingRow {
		t.Fatal("nested ExpandListColumn did not independently close its cursor and retain the failed owner")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second parent Close() = %v, want successful nested cleanup retry", err)
	}
	if iterator.nested != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("parent retained nested ExpandListColumn after successful cleanup retry")
	}
	if nested.pendingRowOwner != nil || nested.hasPendingRow || nested.items != nil {
		t.Fatal("nested ExpandListColumn retained row/cursor ownership after parent retry")
	}
	if source.releaseCalls != 2 {
		t.Fatalf("nested source owner release calls = %d, want 2", source.releaseCalls)
	}
}

type p3276NestedCloseRetryIterator struct {
	closeCalls int
}

func (it *p3276NestedCloseRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p3276NestedCloseRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return errors.New("nested table child close retry")
	}
	return nil
}

func (it *p3276NestedCloseRetryIterator) tableIteratorCleanupPending() bool {
	return it.closeCalls == 1
}

func TestExpandListColumnCloseRetriesNestedExpandTableChild(t *testing.T) {
	leaf := &p3276NestedCloseRetryIterator{}
	expandTable := &expandTableColumnIterator{nested: leaf}
	expandList := &expandListColumnIterator{inner: expandTable}

	firstErr := expandList.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "nested table child close retry") {
		t.Fatalf("first ExpandListColumn Close() = %v, want nested ExpandTableColumn child close failure", firstErr)
	}
	if expandList.inner != expandTable || expandTable.nested != leaf {
		t.Fatal("ExpandListColumn detached ExpandTableColumn while its nested child cleanup was pending")
	}
	if leaf.closeCalls != 1 || !expandTable.tableIteratorCleanupPending() {
		t.Fatalf("after first Close: leaf close calls=%d cleanup pending=%t, want 1/true", leaf.closeCalls, expandTable.tableIteratorCleanupPending())
	}

	if err := expandList.Close(); err != nil {
		t.Fatalf("second ExpandListColumn Close() = %v, want successful nested cleanup retry", err)
	}
	if expandList.inner != nil || expandTable.nested != nil || expandTable.tableIteratorCleanupPending() {
		t.Fatal("successful retry left nested ExpandTableColumn ownership attached")
	}
	if leaf.closeCalls != 2 {
		t.Fatalf("leaf Close calls=%d, want 2", leaf.closeCalls)
	}
}

type p3276CleanupNextRetryIterator struct {
	nextErr       error
	closeErr      error
	closeFailures int
	nextCalls     int
	closeCalls    int
	pending       bool
}

func (it *p3276CleanupNextRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *p3276CleanupNextRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls <= it.closeFailures {
		it.pending = true
		return it.closeErr
	}
	it.pending = false
	return nil
}

func (it *p3276CleanupNextRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestExpandWrappersKeepNestedNextCleanupFailureRetryable(t *testing.T) {
	nextErr := errors.New("nested iterator EOF cleanup diagnostic")
	closeErr := errors.New("nested iterator Close retry failure")

	t.Run("expand-list-over-expand-table", func(t *testing.T) {
		leaf := &p3276CleanupNextRetryIterator{
			nextErr: nextErr, closeErr: closeErr, closeFailures: 2, pending: true,
		}
		expandTable := &expandTableColumnIterator{nested: leaf}
		expandList := &expandListColumnIterator{inner: expandTable}

		_, ok, firstErr := expandList.Next(NewEvaluationContext())
		if ok || firstErr == nil {
			t.Fatalf("first Next() = (ok=%v, err=%v), want nested cleanup error", ok, firstErr)
		}
		if expandList.terminalErr != nil || expandTable.terminalErr != nil {
			t.Fatalf("cleanup-only failure promoted to terminal errors: list=%v table=%v", expandList.terminalErr, expandTable.terminalErr)
		}
		if expandList.inner != expandTable || expandTable.nested != leaf || !expandList.tableIteratorCleanupPending() {
			t.Fatal("nested cleanup ownership was lost after transient child Close failure")
		}
		if leaf.closeCalls != 2 {
			t.Fatalf("leaf Close calls=%d, want 2 failed cleanup attempts", leaf.closeCalls)
		}

		if err := expandList.Close(); err != nil {
			t.Fatalf("Close retry=%v, want successful cleanup", err)
		}
		if expandList.inner != nil || expandTable.nested != nil || expandList.tableIteratorCleanupPending() {
			t.Fatal("successful retry left nested ownership pending")
		}
		if leaf.closeCalls != 3 {
			t.Fatalf("leaf Close calls=%d, want 3 including successful retry", leaf.closeCalls)
		}
	})

	t.Run("expand-table-over-expand-list", func(t *testing.T) {
		leaf := &p3276CleanupNextRetryIterator{
			nextErr: nextErr, closeErr: closeErr, closeFailures: 2, pending: true,
		}
		expandList := &expandListColumnIterator{inner: leaf}
		expandTable := &expandTableColumnIterator{outer: expandList}

		_, ok, firstErr := expandTable.Next(NewEvaluationContext())
		if ok || firstErr == nil {
			t.Fatalf("first Next() = (ok=%v, err=%v), want nested cleanup error", ok, firstErr)
		}
		if expandTable.terminalErr != nil || expandList.terminalErr != nil {
			t.Fatalf("cleanup-only failure promoted to terminal errors: table=%v list=%v", expandTable.terminalErr, expandList.terminalErr)
		}
		if expandTable.outer != expandList || expandList.inner != leaf || !expandTable.tableIteratorCleanupPending() {
			t.Fatal("nested cleanup ownership was lost after transient child Close failure")
		}
		if leaf.closeCalls != 2 {
			t.Fatalf("leaf Close calls=%d, want 2 failed cleanup attempts", leaf.closeCalls)
		}

		if err := expandTable.Close(); err != nil {
			t.Fatalf("Close retry=%v, want successful cleanup", err)
		}
		if expandTable.outer != nil || expandList.inner != nil || expandTable.tableIteratorCleanupPending() {
			t.Fatal("successful retry left nested ownership pending")
		}
		if leaf.closeCalls != 3 {
			t.Fatalf("leaf Close calls=%d, want 3 including successful retry", leaf.closeCalls)
		}
	})
}

func TestNestedJoinExpandWrappersKeepNestedNextCleanupRetryable(t *testing.T) {
	nextErr := errors.New("nested join expansion EOF cleanup diagnostic")
	closeErr := errors.New("nested join expansion child close retry")
	leaf := &p3276CleanupNextRetryIterator{
		nextErr: nextErr, closeErr: closeErr, closeFailures: 2, pending: true,
	}
	expandTable := &expandTableColumnIterator{nested: leaf}
	expandList := &expandListColumnIterator{inner: expandTable}

	_, ok, firstErr := expandList.Next(NewEvaluationContext())
	if ok || firstErr == nil {
		t.Fatalf("first three-layer Next() = (ok=%v, err=%v), want nested cleanup error", ok, firstErr)
	}
	if expandList.terminalErr != nil || expandTable.terminalErr != nil {
		t.Fatalf("cleanup-only failure promoted to terminal errors: list=%v table=%v", expandList.terminalErr, expandTable.terminalErr)
	}
	if expandList.inner != expandTable || expandTable.nested != leaf {
		t.Fatal("three-layer pipeline lost nested iterator ownership after cleanup failure")
	}
	if !expandList.tableIteratorCleanupPending() || !expandTable.tableIteratorCleanupPending() {
		t.Fatal("three-layer pipeline did not retain cleanup-pending state")
	}
	if leaf.nextCalls != 1 || leaf.closeCalls != 2 {
		t.Fatalf("after Next: leaf Next=%d Close=%d, want 1/2", leaf.nextCalls, leaf.closeCalls)
	}

	if err := expandList.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful cleanup", err)
	}
	if expandList.inner != nil || expandTable.nested != nil {
		t.Fatal("successful cleanup retry left nested ownership attached")
	}
	if expandList.tableIteratorCleanupPending() || expandTable.tableIteratorCleanupPending() {
		t.Fatal("successful cleanup retry left pending resources")
	}
	if leaf.closeCalls != 3 {
		t.Fatalf("leaf Close calls=%d, want 3 including successful retry", leaf.closeCalls)
	}
}

// P10-3699 composes the materialized slice leaf with the validating and
// Expand owners. Closing the parent must observe the leaf's released state
// and detach the entire chain on the first attempt.
func TestExpandTableColumnCloseDetachesMaterializedNestedTableIterator(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := TableFromRecords([]Value{row})
	if err != nil {
		t.Fatalf("TableFromRecords: %v", err)
	}
	nested, err := table.Iterate()
	if err != nil {
		t.Fatalf("nested Iterate: %v", err)
	}
	iterator := &expandTableColumnIterator{nested: nested}

	if err := iterator.Close(); err != nil {
		t.Fatalf("ExpandTableColumn Close: %v", err)
	}
	if iterator.nested != nil {
		t.Fatal("ExpandTableColumn retained materialized nested iterator after successful Close")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("ExpandTableColumn reports pending cleanup after materialized child Close")
	}
	if validating, ok := nested.(*validatingTableIterator); ok && validating.inner != nil {
		t.Fatal("validating iterator retained sliceTableIterator after successful Close")
	}
}

type p3706NilClosePendingIterator struct {
	closeCalls int
	pending    bool
}

func (it *p3706NilClosePendingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p3706NilClosePendingIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *p3706NilClosePendingIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestExpandTableColumnRetainsChildWhenNilCloseStillReportsPending(t *testing.T) {
	child := &p3706NilClosePendingIterator{pending: true}
	iterator := &expandTableColumnIterator{nested: child}

	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close() = %v, want retained-child cleanup diagnostic", err)
	}
	if iterator.nested != child || !iterator.nestedClosePending || !iterator.tableIteratorCleanupPending() {
		t.Fatal("ExpandTableColumn detached child after nil Close while cleanup was still pending")
	}

	child.pending = false
	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close() = %v, want successful retry after child cleanup completed", err)
	}
	if iterator.nested != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("ExpandTableColumn retained child after cleanup probe reported complete")
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls=%d, want 2", child.closeCalls)
	}
}

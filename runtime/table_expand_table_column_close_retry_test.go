package runtime

import (
	"errors"
	"testing"
)

type p1976ExpandRetryCloseIterator struct {
	closeFailure error
	failures int
	closeCalls int
	pending bool
}

func (it *p1976ExpandRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1976ExpandRetryCloseIterator) Close() error {
	it.closeCalls++
	if it.failures > 0 {
		it.failures--
		return it.closeFailure
	}
	it.pending = false
	return nil
}

func (it *p1976ExpandRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

type p1976ExpandHistoricalCloseIterator struct {
	closeFailure error
	closeCalls int
}

func (it *p1976ExpandHistoricalCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1976ExpandHistoricalCloseIterator) Close() error {
	it.closeCalls++
	return it.closeFailure
}

func (it *p1976ExpandHistoricalCloseIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestExpandTableColumnRetainsBothChildOwnersForCloseRetry(t *testing.T) {
	nestedFailure := errors.New("nested Expand close transient failure")
	outerFailure := errors.New("outer Expand close transient failure")
	nested := &p1976ExpandRetryCloseIterator{closeFailure: nestedFailure, failures: 1, pending: true}
	outer := &p1976ExpandRetryCloseIterator{closeFailure: outerFailure, failures: 1, pending: true}
	iterator := &expandTableColumnIterator{
		nested: nested,
		outer: outer,
		pendingOuter: NullValue(),
		pendingNestedRow: NullValue(),
		hasPendingNestedRow: true,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, nestedFailure) || !errors.Is(firstErr, outerFailure) {
		t.Fatalf("first Close=%v, want both independent child failures", firstErr)
	}
	if iterator.nested != nested || iterator.outer != outer {
		t.Fatal("failed Close discarded a child iterator that still owns cleanup")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Expand did not expose transitive pending cleanup ownership")
	}
	if nested.closeCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("first close calls nested=%d outer=%d, want 1/1", nested.closeCalls, outer.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want both child cleanup retries to succeed", err)
	}
	if iterator.nested != nil || iterator.outer != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful Close retry retained child ownership")
	}
	if nested.closeCalls != 2 || outer.closeCalls != 2 {
		t.Fatalf("retry close calls nested=%d outer=%d, want 2/2", nested.closeCalls, outer.closeCalls)
	}
	if iterator.closeErr != nil {
		t.Fatalf("closeErr=%v after successful retry, want nil retryable diagnostics", iterator.closeErr)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close=%v, want idempotent success", err)
	}
	if nested.closeCalls != 2 || outer.closeCalls != 2 {
		t.Fatalf("third Close replayed callbacks: nested=%d outer=%d", nested.closeCalls, outer.closeCalls)
	}
}

func TestExpandTableColumnDropsAlreadyCleanChildButPreservesDiagnostic(t *testing.T) {
	historicalFailure := errors.New("Expand child historical close diagnostic")
	nested := &p1976ExpandHistoricalCloseIterator{closeFailure: historicalFailure}
	iterator := &expandTableColumnIterator{nested: nested}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, historicalFailure) {
		t.Fatalf("first Close=%v, want historical child diagnostic", firstErr)
	}
	if iterator.nested != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("Expand retained a child that reported cleanup already complete")
	}
	if err := iterator.Close(); !errors.Is(err, historicalFailure) {
		t.Fatalf("second Close=%v, want preserved historical diagnostic", err)
	}
	if nested.closeCalls != 1 {
		t.Fatalf("historical child Close calls=%d, want exactly once", nested.closeCalls)
	}
}

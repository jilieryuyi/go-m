package runtime

import (
	"errors"
	"fmt"
	"strings"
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


// P10-1986 returns a fresh wrapper on each Close attempt while retaining the
// same underlying cause. Parent cleanup must deduplicate by cause identity,
// not by comparing one wrapper against another wrapper.
type p1986ExpandWrappedRetryIterator struct {
	calls int
	failures int
	cause error
}

func (it *p1986ExpandWrappedRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1986ExpandWrappedRetryIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("close attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p1986ExpandWrappedRetryIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestExpandTableColumnDeduplicatesWrappedCloseErrorsAcrossRetries(t *testing.T) {
	nestedCause := errors.New("P10-1986 nested refund failure")
	outerCause := errors.New("P10-1986 outer refund failure")
	nested := &p1986ExpandWrappedRetryIterator{failures: 3, cause: nestedCause}
	outer := &p1986ExpandWrappedRetryIterator{failures: 3, cause: outerCause}
	iterator := &expandTableColumnIterator{nested: nested, outer: outer}

	for attempt := 1; attempt <= 3; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, nestedCause) || !errors.Is(err, outerCause) {
			t.Fatalf("Close attempt %d=%v, want both independent causes", attempt, err)
		}
		if got := strings.Count(err.Error(), nestedCause.Error()); got != 1 {
			t.Fatalf("nested cause appears %d times after attempt %d: %v", got, attempt, err)
		}
		if got := strings.Count(err.Error(), outerCause.Error()); got != 1 {
			t.Fatalf("outer cause appears %d times after attempt %d: %v", got, attempt, err)
		}
		if iterator.nested != nested || iterator.outer != outer {
			t.Fatalf("attempt %d discarded an owner with pending cleanup", attempt)
		}
		if nested.calls != attempt || outer.calls != attempt {
			t.Fatalf("attempt %d close calls nested=%d outer=%d", attempt, nested.calls, outer.calls)
		}
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("successful cleanup retry=%v, want stale retryable diagnostics cleared", err)
	}
	if iterator.nested != nil || iterator.outer != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if iterator.closeErr != nil {
		t.Fatalf("closeErr after successful retry=%v, want nil", iterator.closeErr)
	}
	if nested.calls != 4 || outer.calls != 4 {
		t.Fatalf("successful retry calls nested=%d outer=%d, want 4/4", nested.calls, outer.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v", err)
	}
	if nested.calls != 4 || outer.calls != 4 {
		t.Fatalf("idempotent Close replayed callbacks: nested=%d outer=%d", nested.calls, outer.calls)
	}
}

type p2012ExpandTransitionChild struct {
	calls int
	firstErr error
	finalErr error
}

func (it *p2012ExpandTransitionChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2012ExpandTransitionChild) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.firstErr
	}
	if it.calls == 2 {
		return it.finalErr
	}
	return nil
}

func (it *p2012ExpandTransitionChild) tableIteratorCleanupPending() bool {
	return it.calls == 1
}

// P10-2012: once a child reports cleanup complete, earlier retryable
// diagnostics must not be promoted into its permanent historical error.
func TestExpandTableColumnDiscardsEarlierPendingCloseDiagnostics(t *testing.T) {
	firstFailure := errors.New("P10-2012 retryable child close failure")
	finalFailure := errors.New("P10-2012 completed child close diagnostic")
	child := &p2012ExpandTransitionChild{firstErr: firstFailure, finalErr: finalFailure}
	iterator := &expandTableColumnIterator{nested: child}

	first := iterator.Close()
	if !errors.Is(first, firstFailure) || errors.Is(first, finalFailure) {
		t.Fatalf("first Close=%v, want only retryable failure", first)
	}
	if iterator.nested != child || !iterator.nestedClosePending {
		t.Fatal("first Close did not retain pending child ownership")
	}

	second := iterator.Close()
	if !errors.Is(second, finalFailure) || errors.Is(second, firstFailure) {
		t.Fatalf("second Close=%v, want only final completed diagnostic", second)
	}
	if iterator.nested != nil || iterator.nestedClosePending {
		t.Fatal("completed child cleanup retained ownership")
	}
	if iterator.nestedCloseErr == nil || !errors.Is(iterator.nestedCloseErr, finalFailure) ||
		errors.Is(iterator.nestedCloseErr, firstFailure) {
		t.Fatalf("nestedCloseErr=%v, want only final diagnostic", iterator.nestedCloseErr)
	}

	third := iterator.Close()
	if !errors.Is(third, finalFailure) || errors.Is(third, firstFailure) {
		t.Fatalf("third Close=%v, want stable final diagnostic only", third)
	}
	if child.calls != 2 {
		t.Fatalf("child Close calls=%d, want exactly 2", child.calls)
	}
}

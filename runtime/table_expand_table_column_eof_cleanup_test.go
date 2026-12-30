package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type p1975ExpandEOFIterator struct {
	closeErr   error
	nextCalls  int
	closeCalls int
}

func (it *p1975ExpandEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *p1975ExpandEOFIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p1975ExpandEOFIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnEOFCloseFailureStaysOutOfTerminalState(t *testing.T) {
	closeFailure := errors.New("ExpandTableColumn outer EOF close failure")
	outer := &p1975ExpandEOFIterator{closeErr: closeFailure}
	iterator := &expandTableColumnIterator{outer: outer}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next=(ok=%t, err=%v), want outer Close failure", ok, firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil after successful EOF", iterator.terminalErr)
	}
	if got := strings.Count(firstErr.Error(), closeFailure.Error()); got != 1 {
		t.Fatalf("first EOF error contains close failure %d times, want 1: %v", got, firstErr)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want cached outer Close failure", ok, secondErr)
	}
	if got := strings.Count(secondErr.Error(), closeFailure.Error()); got != 1 {
		t.Fatalf("closed Next contains close failure %d times, want 1: %v", got, secondErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr after closed Next=%v, want nil", iterator.terminalErr)
	}
	if outer.nextCalls != 1 || outer.closeCalls != 1 {
		t.Fatalf("outer calls Next=%d Close=%d, want 1/1", outer.nextCalls, outer.closeCalls)
	}
}

type p2023EOFCleanupLeaf struct {
	calls    int
	failures int
	cause    error
}

func (it *p2023EOFCleanupLeaf) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2023EOFCleanupLeaf) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return fmt.Errorf("EOF cleanup attempt %d: %w", it.calls, it.cause)
	}
	return nil
}

func (it *p2023EOFCleanupLeaf) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

// P10-2023 covers the EOF cleanup error returned by a child Next call. The
// Expand wrapper must not classify that cleanup-only failure as a permanent
// evaluation error or duplicate it in terminalErr while attempting cleanup.
func TestExpandTableColumnKeepsOuterEOFCleanupOutOfTerminalError(t *testing.T) {
	cause := errors.New("P10-2023 source EOF cleanup failure")
	leaf := &p2023EOFCleanupLeaf{failures: 2, cause: cause}
	distinct := &distinctTableIterator{inner: leaf, seen: make(map[string]struct{})}
	// This fixture starts after Group materialization; source is intentionally absent.
	group := &groupLazyIterator{inner: distinct, initialized: true}
	expand := &expandTableColumnIterator{outer: group}

	_, ok, firstErr := expand.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, cause) {
		t.Fatalf("first Next=(ok=%t, err=%v), want EOF cleanup failure", ok, firstErr)
	}
	if got := strings.Count(firstErr.Error(), cause.Error()); got != 1 {
		t.Fatalf("first Next repeats cleanup diagnostic %d times: %v", got, firstErr)
	}
	if expand.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for cleanup-only EOF failure", expand.terminalErr)
	}
	if expand.outer != group || !expand.tableIteratorCleanupPending() {
		t.Fatalf("Expand ownership after EOF cleanup: outerSame=%t outerType=%T expandPending=%t groupInnerSame=%t groupInnerType=%T groupPending=%t distinctInnerSame=%t distinctInnerType=%T distinctPending=%t leafCalls=%d leafPending=%t",
			expand.outer == group, expand.outer, expand.tableIteratorCleanupPending(),
			group.inner == distinct, group.inner, group.tableIteratorCleanupPending(),
			distinct.inner == leaf, distinct.inner, distinct.tableIteratorCleanupPending(),
			leaf.calls, leaf.tableIteratorCleanupPending())
	}
	if group.inner != distinct || distinct.inner != leaf {
		t.Fatalf("Group-Distinct ownership chain broken after EOF cleanup: groupInner=%T distinctInner=%T leafCalls=%d leafPending=%t",
			group.inner, distinct.inner, leaf.calls, leaf.tableIteratorCleanupPending())
	}
	if leaf.calls != 2 {
		t.Fatalf("leaf Close calls after Next=%d, want two bounded attempts", leaf.calls)
	}

	if err := expand.Close(); err != nil {
		t.Fatalf("Close retry after EOF cleanup failure: %v", err)
	}
	if leaf.calls != 3 {
		t.Fatalf("leaf Close calls after successful retry=%d, want 3", leaf.calls)
	}
	if expand.outer != nil || group.inner != nil || distinct.inner != nil {
		t.Fatal("successful cleanup retry retained a nested owner")
	}
	if expand.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("successful retry left transitive cleanup pending")
	}
}

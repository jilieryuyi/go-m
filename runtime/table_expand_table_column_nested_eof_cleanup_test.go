package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestExpandTableColumnNestedEOFCleanupDoesNotDuplicateTerminalError(t *testing.T) {
	nestedFailure := errors.New("nested EOF cleanup failure")
	outerFailure := errors.New("outer EOF cleanup failure")
	nested := &p1976ExpandRetryCloseIterator{closeFailure: nestedFailure, failures: 2, pending: true}
	outer := &p1976ExpandRetryCloseIterator{closeFailure: outerFailure, failures: 1, pending: true}
	iterator := &expandTableColumnIterator{nested: nested, outer: outer}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil {
		t.Fatalf("first Next=(ok=%v, err=%v), want cleanup failure", ok, firstErr)
	}
	if !errors.Is(firstErr, nestedFailure) || !errors.Is(firstErr, outerFailure) {
		t.Fatalf("first Next error=%v, want both child cleanup causes", firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for cleanup-only EOF failure", iterator.terminalErr)
	}
	if got := strings.Count(firstErr.Error(), nestedFailure.Error()); got != 1 {
		t.Fatalf("nested failure appears %d times in first error, want once: %v", got, firstErr)
	}
	if got := strings.Count(firstErr.Error(), outerFailure.Error()); got != 1 {
		t.Fatalf("outer failure appears %d times in first error, want once: %v", got, firstErr)
	}

	secondErr := iterator.Next
	_ = secondErr
	_, _, closedErr := iterator.Next(NewEvaluationContext())
	if !errors.Is(closedErr, nestedFailure) || !errors.Is(closedErr, outerFailure) {
		t.Fatalf("closed Next error=%v, want both cleanup causes", closedErr)
	}
	if got := strings.Count(closedErr.Error(), nestedFailure.Error()); got != 1 {
		t.Fatalf("nested failure appears %d times in closed Next, want once: %v", got, closedErr)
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

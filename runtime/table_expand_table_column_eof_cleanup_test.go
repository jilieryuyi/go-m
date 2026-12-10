package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p1975ExpandEOFIterator struct {
	closeErr error
	nextCalls int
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

package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p1973GroupEOFSource struct {
	rows []Value
	index int
	closeErr error
	closeCalls int
}

func (it *p1973GroupEOFSource) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *p1973GroupEOFSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p1973GroupEOFSource) tableIteratorCleanupPending() bool { return false }

func p1973AssertSingleCause(t *testing.T, err, cause error, label string) {
	t.Helper()
	if !errors.Is(err, cause) {
		t.Fatalf("%s error=%v, want cause %v", label, err, cause)
	}
	if got := strings.Count(err.Error(), cause.Error()); got != 1 {
		t.Fatalf("%s contains cause %d times, want 1: %v", label, got, err)
	}
}

func TestLazyGroupEOFCloseFailureStaysOutOfTerminalState(t *testing.T) {
	closeFailure := errors.New("lazy Group EOF close failure")
	source := &p1973GroupEOFSource{closeErr: closeFailure}
	iterator := &groupLazyIterator{
		initialized: true,
		inner: source,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok {
		t.Fatal("Next returned a row after EOF")
	}
	p1973AssertSingleCause(t, firstErr, closeFailure, "first EOF Next")
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for successful EOF", iterator.terminalErr)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok {
		t.Fatal("closed Next returned a row")
	}
	p1973AssertSingleCause(t, secondErr, closeFailure, "closed Next")
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestLocalStreamingGroupEOFCloseFailureStaysOutOfTerminalState(t *testing.T) {
	closeFailure := errors.New("local streaming Group EOF close failure")
	row := mustRecord(t, RecordField{Name: "region", Value: TextValue("North")})
	source := &p1973GroupEOFSource{rows: []Value{row}, closeErr: closeFailure}
	iterator := &localGroupStreamingIterator{
		inner: source,
		keys: []string{"region"},
		inputColumns: []TableColumn{{Name: "region", TypeName: "text"}},
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if !ok || firstErr != nil {
		t.Fatalf("first Next=(ok=%t, err=%v), want one group", ok, firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil after successful group output", iterator.terminalErr)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok {
		t.Fatal("closed Next returned a row")
	}
	p1973AssertSingleCause(t, secondErr, closeFailure, "closed Next")
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for EOF cleanup failure", iterator.terminalErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestLocalStreamingGroupReadAndCloseFailuresRemainIndependent(t *testing.T) {
	readFailure := errors.New("local streaming Group read failure")
	closeFailure := errors.New("local streaming Group close failure")
	source := &p8207GroupDualFailureSource{nextErr: readFailure, closeErr: closeFailure}
	iterator := &localGroupStreamingIterator{inner: source}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, readFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next=(ok=%t, err=%v), want read and close failures", ok, firstErr)
	}
	if iterator.terminalErr != readFailure {
		t.Fatalf("terminalErr=%v, want only operation failure %v", iterator.terminalErr, readFailure)
	}
	if iterator.closeErr != closeFailure {
		t.Fatalf("closeErr=%v, want only cleanup failure %v", iterator.closeErr, closeFailure)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(secondErr, readFailure) || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want both independent causes", ok, secondErr)
	}
	p1973AssertSingleCause(t, secondErr, readFailure, "closed Next operation cause")
	p1973AssertSingleCause(t, secondErr, closeFailure, "closed Next cleanup cause")
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

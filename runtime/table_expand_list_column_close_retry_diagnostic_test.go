package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p2011ExpandListCloseChild struct {
	calls int
	failuresRemaining int
	pending bool
	failure error
}

func (it *p2011ExpandListCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2011ExpandListCloseChild) Close() error {
	it.calls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *p2011ExpandListCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2011: a transient child Close error must not become a permanent
// ExpandList diagnostic after the child later completes cleanup.
func TestExpandListColumnClearsTransientChildCloseDiagnostic(t *testing.T) {
	failure := errors.New("P10-2011 transient child cleanup")
	child := &p2011ExpandListCloseChild{
		failuresRemaining: 2,
		pending: true,
		failure: failure,
	}
	iterator := &expandListColumnIterator{inner: child}

	for attempt := 1; attempt <= 2; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, failure) {
			t.Fatalf("Close attempt %d=%v, want transient child failure", attempt, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("attempt %d lost child cleanup ownership", attempt)
		}
		if iterator.closeErr != nil {
			t.Fatalf("attempt %d cached retryable child error in closeErr: %v", attempt, iterator.closeErr)
		}
		if child.calls != attempt {
			t.Fatalf("attempt %d child Close calls=%d", attempt, child.calls)
		}
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("successful cleanup retry=%v, want transient diagnostic cleared", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained child ownership")
	}
	if iterator.closeErr != nil {
		t.Fatalf("closeErr after successful retry=%v, want nil", iterator.closeErr)
	}
	if child.calls != 3 || child.pending {
		t.Fatalf("child calls=%d pending=%t, want 3/false", child.calls, child.pending)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close=%v", err)
	}
	if child.calls != 3 {
		t.Fatalf("idempotent Close replayed child callback: calls=%d", child.calls)
	}
}

type p2011ExpandListHistoricalChild struct {
	calls int
	failure error
}

func (it *p2011ExpandListHistoricalChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p2011ExpandListHistoricalChild) Close() error {
	it.calls++
	return it.failure
}

func (it *p2011ExpandListHistoricalChild) tableIteratorCleanupPending() bool {
	return false
}

func TestExpandListColumnPreservesDiagnosticFromAlreadyCleanChild(t *testing.T) {
	failure := errors.New("P10-2011 historical child close diagnostic")
	child := &p2011ExpandListHistoricalChild{failure: failure}
	iterator := &expandListColumnIterator{inner: child}

	if err := iterator.Close(); !errors.Is(err, failure) {
		t.Fatalf("first Close=%v, want historical diagnostic", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("ExpandList retained child after it reported cleanup complete")
	}
	if err := iterator.Close(); !errors.Is(err, failure) {
		t.Fatalf("second Close=%v, want preserved historical diagnostic", err)
	}
	if child.calls != 1 {
		t.Fatalf("historical child Close calls=%d, want exactly 1", child.calls)
	}
}


func TestExpandListPendingChildCloseDiagnosticIsNotDuplicated(t *testing.T) {
	failure := errors.New("ExpandList pending child close diagnostic")
	child := &p2011ExpandListCloseChild{
		failuresRemaining: 1,
		pending: true,
		failure: failure,
	}
	iterator := &expandListColumnIterator{inner: child}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, failure) {
		t.Fatalf("first Close=%v, want pending child diagnostic", firstErr)
	}
	if got := strings.Count(firstErr.Error(), failure.Error()); got != 1 {
		t.Fatalf("first Close contains child diagnostic %d times, want once: %v", got, firstErr)
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, failure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want pending child diagnostic", ok, nextErr)
	}
	if got := strings.Count(nextErr.Error(), failure.Error()); got != 1 {
		t.Fatalf("closed Next contains child diagnostic %d times, want once: %v", got, nextErr)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup", err)
	}
	if iterator.closeRetryErr != nil || iterator.inner != nil {
		t.Fatal("successful retry retained child diagnostic or ownership")
	}
}

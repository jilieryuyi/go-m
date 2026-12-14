package runtime

import (
	"strings"
	"errors"
	"testing"
)

type groupCloseCountingIterator struct {
	closeCalls int
}

func (it *groupCloseCountingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCloseCountingIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *groupCloseCountingIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalCloseRetainsReservationAfterRefundFailure(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	source := &groupCloseCountingIterator{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close error = %v, want retained reservation refund error", firstErr)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 64 {
		t.Fatal("first Close discarded the live retained reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls after first Close = %d, want 1", source.closeCalls)
	}

	// Restore the aggregate balance. A repeated Close retries only the local
	// reservation refund; it must not invoke upstream Close a second time.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), "group retained reservation release") {
		t.Fatalf("second Close error = %v, want stable cached cleanup error", err)
	}
	if iterator.retainedReservation != nil {
		t.Fatal("successful retry did not clear the released reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}


// groupCloseCompletedDiagnosticIterator models a child whose Close returns
// a diagnostic even though its own cleanup has completed.
type groupCloseCompletedDiagnosticIterator struct {
	closeCalls int
}

func (it *groupCloseCompletedDiagnosticIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCloseCompletedDiagnosticIterator) Close() error {
	it.closeCalls++
	return errors.New("historical child close diagnostic")
}

func (it *groupCloseCompletedDiagnosticIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestGroupCloseDoesNotReplayCompletedChildAfterReservationRetry(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	child := &groupCloseCompletedDiagnosticIterator{}
	iterator := &localGroupStreamingIterator{
		inner: child,
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "historical child close diagnostic") {
		t.Fatalf("first Close error=%v, want child diagnostic", firstErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls after first attempt=%d, want 1", child.closeCalls)
	}
	if iterator.inner != nil {
		t.Fatal("completed child cleanup handle was retained")
	}
	if iterator.retainedReservation != reservation {
		t.Fatal("failed reservation refund lost its owner")
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "historical child close diagnostic") {
		t.Fatalf("retry Close error=%v, want persistent child diagnostic", secondErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls after reservation retry=%d, want still 1", child.closeCalls)
	}
	if iterator.retainedReservation != nil || context.BytesConsumed() != 0 {
		t.Fatalf("reservation after retry=%p context bytes=%d, want nil/0",
			iterator.retainedReservation, context.BytesConsumed())
	}
}

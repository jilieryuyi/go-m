package runtime

import (
	"strings"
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

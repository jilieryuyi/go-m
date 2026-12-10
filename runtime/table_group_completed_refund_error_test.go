package runtime

import (
	"strings"
	"testing"
)

func TestGroupLocalCompletedGroupRefundFailureSurfacesOnNext(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	released, err := tableRetainedRowBytes(1)
	if err != nil {
		t.Fatalf("tableRetainedRowBytes: %v", err)
	}
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(released); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(released) {
		t.Fatal("failed to create aggregate/token mismatch")
	}

	source := &groupCloseCountingIterator{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		activeRows: []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext: context,
	}
	iterator.clearActiveGroup()
	if iterator.terminalErr == nil || !strings.Contains(iterator.terminalErr.Error(), "group completed reservation release") {
		t.Fatalf("terminal error after completed-group cleanup = %v, want refund failure", iterator.terminalErr)
	}
	if reservation.Bytes() != released {
		t.Fatalf("reservation bytes after failed refund = %d, want %d", reservation.Bytes(), released)
	}

	// The current output has already been published by the preceding Next.
	// The following Next must report the deferred cleanup error and close once.
	if _, ok, err := iterator.Next(context); ok || err == nil ||
		!strings.Contains(err.Error(), "group completed reservation release") {
		t.Fatalf("following Next=(ok=%t, err=%v), want deferred cleanup failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != released {
		t.Fatal("failed terminal cleanup discarded the live reservation")
	}

	// Repair the aggregate ledger and retry cleanup through Close.
	if err := context.consumeBytes(released); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	_ = iterator.Close() // The original close error remains cached for replay.
	if iterator.retainedReservation != nil {
		t.Fatal("successful cleanup retry did not clear the reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}

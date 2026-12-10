package runtime

import (
	"strings"
	"testing"
)

func TestStreamJoinCloseRetriesFailedReservationRefund(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	left := &matchingRowsTestIterator{}
	iterator := &streamJoinIterator{
		left: left,
		outputReservation: reservation,
		pendingOutput: NullValue(),
		hasPendingOutput: true,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "pending output reservation release") {
		t.Fatalf("first Close() = %v, want output reservation cleanup error", firstErr)
	}
	if !iterator.closed || iterator.outputReservation != reservation {
		t.Fatal("failed Close lost the retained reservation owner")
	}
	if left.closeCalls != 1 {
		t.Fatalf("left source Close calls = %d, want 1", left.closeCalls)
	}

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "pending output reservation release") {
		t.Fatalf("second Close() = %v, want cached original cleanup error", secondErr)
	}
	if iterator.outputReservation != nil {
		t.Fatal("repeated Close did not release the retained reservation")
	}
	if left.closeCalls != 1 {
		t.Fatalf("left source Close calls after retry = %d, want 1", left.closeCalls)
	}
}

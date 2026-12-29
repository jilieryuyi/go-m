package runtime

import (
	"strings"
	"testing"
)

func TestReleaseReservationAndInvalidateSuppressesUnpublishedResult(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create reservation/accounting mismatch")
	}

	result := &Table{}
	var resultErr error
	releaseReservationAndInvalidate(reservation, "test staging cleanup", &resultErr, func() {
		result = nil
	})
	if resultErr == nil || !strings.Contains(resultErr.Error(), "test staging cleanup") {
		t.Fatalf("cleanup error = %v, want propagated cleanup failure", resultErr)
	}
	if result != nil {
		t.Fatal("unpublished result was not invalidated after cleanup failure")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("reservation bytes after failed release = %d, want 64 retained for retry", got)
	}

	// Repair the aggregate ledger and retry the exact reservation owner.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("repair aggregate ledger: %v", err)
	}
	releaseReservationAndInvalidate(reservation, "test staging cleanup retry", &resultErr, func() {
		result = nil
	})
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("reservation bytes after retry = %d, want 0", got)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
	if result != nil {
		t.Fatal("result was republished after cleanup retry")
	}
}

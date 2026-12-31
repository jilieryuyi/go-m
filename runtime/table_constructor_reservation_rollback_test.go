package runtime

import (
	"errors"
	"testing"
)

func TestReleaseReservationAndJoinPreservesFailedOwner(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	// Deliberately corrupt the aggregate balance to model an accounting
	// interference. Release must fail without consuming the token's ownership.
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	operationErr := errors.New("constructor validation failed")
	resultErr := operationErr
	releaseReservationAndJoin(reservation, "constructor rollback", &resultErr)

	if !errors.Is(resultErr, operationErr) {
		t.Fatalf("joined error %v does not preserve operation error", resultErr)
	}
	if resultErr == operationErr {
		t.Fatal("cleanup failure was not joined into the operation error")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("reservation bytes after failed cleanup = %d, want 64", got)
	}

	// Repair the accounting and verify the exact same token remains retryable.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("retry Release: %v", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}

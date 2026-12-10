package runtime

import (
	"strings"
	"testing"
)

func TestReleaseRetainedReservationsAttemptsAllTokensAfterPartialFailure(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 512)
	reservations := make([]*retainedByteReservation, 3)
	for i := range reservations {
		reservations[i] = newRetainedByteReservation(context)
		if err := reservations[i].Reserve(64); err != nil {
			t.Fatalf("reservation %d Reserve: %v", i, err)
		}
	}
	// Leave only two tokens' worth in the aggregate ledger. Reverse-order
	// cleanup must release the last two tokens and report the first token's
	// failed refund without abandoning the rest of the stack.
	if !context.releaseBytes(64) {
		t.Fatal("failed to inject aggregate/token mismatch")
	}
	err := releaseRetainedReservations(reservations, "test multi-owner cleanup")
	if err == nil || !strings.Contains(err.Error(), "reservation 0 release") {
		t.Fatalf("cleanup error = %v, want reservation 0 release failure", err)
	}
	if reservations[0].Bytes() != 64 || reservations[0].Context() != context {
		t.Fatal("failed first token did not retain retryable ownership")
	}
	for i := 1; i < len(reservations); i++ {
		if reservations[i].Bytes() != 0 || reservations[i].Context() != nil {
			t.Fatalf("reservation %d was not released after an earlier cleanup failure", i)
		}
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("aggregate bytes after partial cleanup = %d, want 0", got)
	}

	// Repair the aggregate balance and retry the still-owned token. Released
	// tokens are idempotent and cannot be charged or refunded a second time.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := releaseRetainedReservations(reservations, "test multi-owner retry"); err != nil {
		t.Fatalf("retry cleanup: %v", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("aggregate bytes after retry = %d, want 0", got)
	}
}

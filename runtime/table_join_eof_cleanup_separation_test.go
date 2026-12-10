package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestStreamingJoinEOFDoesNotDuplicateCleanupFailure(t *testing.T) {
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(8); err != nil {
		t.Fatalf("reserve output bytes: %v", err)
	}
	// Simulate an accounting inconsistency so the final Close cannot refund
	// this token. The live token must remain owned and its cleanup error must
	// be reported exactly once by subsequent closed-state Next calls.
	if !ctx.releaseBytes(8) {
		t.Fatal("failed to prepare cleanup fault")
	}

	iterator := &streamJoinIterator{
		left: &sliceTableIterator{},
		initialized: true,
		outputReservation: reservation,
	}

	_, ok, firstErr := iterator.Next(ctx)
	if ok || firstErr == nil {
		t.Fatalf("EOF Next=(ok=%t, err=%v), want cleanup failure", ok, firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr=%v, want nil for successful Join EOF", iterator.terminalErr)
	}
	cause := "join pending output reservation release"
	if !strings.Contains(firstErr.Error(), cause) {
		t.Fatalf("first EOF error=%v, want %q", firstErr, cause)
	}
	if got := strings.Count(firstErr.Error(), cause); got != 1 {
		t.Fatalf("first EOF error contains cleanup diagnostic %d times, want 1: %v", got, firstErr)
	}

	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || secondErr == nil {
		t.Fatalf("closed Next=(ok=%t, err=%v), want cached cleanup failure", ok, secondErr)
	}
	if got := strings.Count(secondErr.Error(), cause); got != 1 {
		t.Fatalf("closed Next contains cleanup diagnostic %d times, want 1: %v", got, secondErr)
	}
	if !errors.Is(secondErr, firstErr) && secondErr.Error() != firstErr.Error() {
		t.Fatalf("closed Next error=%v, want same cleanup diagnostic as first EOF %v", secondErr, firstErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminalErr after closed Next=%v, want nil", iterator.terminalErr)
	}
}

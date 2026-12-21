package runtime

import (
	"errors"
	"testing"
)

// P10-2006 verifies that Distinct retains a closed Group child while the
// Group's independent retained-byte refund is still pending. Repairing the
// ledger must let the same ownership chain complete without replaying source
// Close or dropping the Group reservation token.
func TestDistinctRetainsGroupUntilRetainedReservationRefundCompletes(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(96); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !ctx.releaseBytes(1) {
		t.Fatal("failed to inject aggregate byte-accounting mismatch")
	}

	source := &p1978CleanupChainLeaf{}
	group := &localGroupStreamingIterator{
		inner: source,
		retainedReservation: reservation,
		resourceContext: ctx,
	}
	distinct := &distinctTableIterator{
		inner: group,
		seen: make(map[string]struct{}),
	}

	firstErr := distinct.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Distinct.Close=%v, want Group retained-resource cleanup failure", firstErr)
	}
	if distinct.inner != group || group.retainedReservation != reservation {
		t.Fatal("Distinct detached Group or Group lost its failed reservation owner")
	}
	if !distinct.tableIteratorCleanupPending() || !group.tableIteratorCleanupPending() {
		t.Fatal("pending Group refund was not propagated through Distinct")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want exactly 1", source.closeCalls)
	}

	// Restore the aggregate ledger. The next root Close must retry the Group
	// reservation only; its already-completed source Close must not be replayed.
	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate byte balance: %v", err)
	}
	if err := distinct.Close(); err != nil {
		t.Fatalf("Distinct.Close after refund repair: %v", err)
	}
	if distinct.inner != nil || group.retainedReservation != nil {
		t.Fatal("successful retry retained the Group ownership handle or reservation")
	}
	if distinct.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() {
		t.Fatal("completed cleanup still reports pending ownership")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after retry=%d, want still 1", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
	// Once Distinct has detached the fully-cleaned Group, repeated Close
	// must not replay the historical child error or refund the token again.
	if err := distinct.Close(); err != nil {
		t.Fatalf("repeated Distinct.Close after completed cleanup: %v", err)
	}
	if distinct.inner != nil || group.retainedReservation != nil {
		t.Fatal("repeated Close resurrected the completed Group ownership chain")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated Close=%d, want still 1", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after repeated Close=%d, want 0", got)
	}
}

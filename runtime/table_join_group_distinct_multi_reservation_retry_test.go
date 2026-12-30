package runtime

import (
	"errors"
	"testing"
)

// P10-2008 exercises two independent retained owners across
// Join -> Group -> Distinct -> source. Both refunds fail on the first root
// Close; repairing the shared ledger must let one retry finish both owners
// without replaying the already-completed source Close.
func TestJoinGroupDistinctRetriesMultipleRetainedReservations(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(112); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	joinReservation := newRetainedByteReservation(ctx)
	if err := joinReservation.Reserve(96); err != nil {
		t.Fatalf("reserve Join bytes: %v", err)
	}
	if !ctx.releaseBytes(208) {
		t.Fatal("failed to inject aggregate byte-accounting mismatch")
	}

	source := &p1978CleanupChainLeaf{}
	distinct := &distinctTableIterator{inner: source, seen: make(map[string]struct{})}
	group := &localGroupStreamingIterator{
		inner: distinct,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}
	join := &streamJoinIterator{
		left: group,
		indexReservation: joinReservation,
	}

	firstErr := join.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Join.Close=%v, want retained-resource cleanup failures", firstErr)
	}
	if join.left != group || group.retainedReservation != groupReservation ||
		join.indexReservation != joinReservation {
		t.Fatal("first Close detached a live owner or lost a failed reservation")
	}
	if !join.tableIteratorCleanupPending() || !group.tableIteratorCleanupPending() {
		t.Fatal("pending ownership was not propagated from Group through Join")
	}
	if group.inner != nil || distinct.inner != nil {
		t.Fatal("completed Distinct cleanup was not detached from Group")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want 1", source.closeCalls)
	}

	// Repair only the Group ledger share first. Group must complete and detach
	// while Join retains its independently failing index reservation.
	if err := ctx.consumeBytes(112); err != nil {
		t.Fatalf("repair Group reservation balance: %v", err)
	}
	secondErr := join.Close()
	if secondErr == nil || !errors.Is(secondErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("second Join.Close=%v, want remaining Join reservation failure", secondErr)
	}
	if join.left != nil || group.retainedReservation != nil || join.indexReservation != joinReservation {
		t.Fatal("partial recovery did not detach completed Group while retaining Join owner")
	}
	if !join.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() {
		t.Fatal("partial recovery reported incorrect root/Group cleanup state")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after partial recovery=%d, want still 1", source.closeCalls)
	}

	// Repair the remaining Join reservation independently.
	if err := ctx.consumeBytes(96); err != nil {
		t.Fatalf("repair Join reservation balance: %v", err)
	}
	if err := join.Close(); err != nil {
		t.Fatalf("Join.Close after final ledger repair: %v", err)
	}
	if join.left != nil || group.retainedReservation != nil || join.indexReservation != nil {
		t.Fatal("successful retry retained a child or reservation owner")
	}
	if join.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() ||
		distinct.tableIteratorCleanupPending() {
		t.Fatal("successful retry left transitive cleanup pending")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after final retry=%d, want still 1", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
}

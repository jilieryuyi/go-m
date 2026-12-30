package runtime

import (
	"errors"
	"strings"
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
		inner:               source,
		retainedReservation: reservation,
		resourceContext:     ctx,
	}
	distinct := &distinctTableIterator{
		inner: group,
		seen:  make(map[string]struct{}),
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

// P10-2359 verifies two nested retained-byte owners can fail independently:
// Group's refund must be retried before Distinct's own refund, and neither
// retry may replay the already-completed leaf Close.
func TestDistinctAndGroupReservationsRecoverInSeparatePhases(t *testing.T) {
	groupContext := NewEvaluationContextWithLimits(nil, 10, 256)
	groupReservation := newRetainedByteReservation(groupContext)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	if !groupContext.releaseBytes(64) {
		t.Fatal("failed to inject Group ledger mismatch")
	}

	distinctContext := NewEvaluationContextWithLimits(nil, 10, 256)
	distinctReservation := newRetainedByteReservation(distinctContext)
	if err := distinctReservation.Reserve(96); err != nil {
		t.Fatalf("reserve Distinct bytes: %v", err)
	}
	if !distinctContext.releaseBytes(96) {
		t.Fatal("failed to inject Distinct ledger mismatch")
	}

	source := &p1978CleanupChainLeaf{}
	group := &localGroupStreamingIterator{
		inner:               source,
		retainedReservation: groupReservation,
		resourceContext:     groupContext,
	}
	distinct := &distinctTableIterator{
		inner:               group,
		seen:                make(map[string]struct{}),
		resourceReservation: distinctReservation,
	}

	firstErr := distinct.Close()
	if firstErr == nil ||
		!errors.Is(firstErr, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Distinct.Close=%v, want nested Group and Distinct cleanup diagnostics", firstErr)
	}
	if distinct.inner != group || group.retainedReservation != groupReservation ||
		distinct.resourceReservation != distinctReservation ||
		groupReservation.Bytes() != 64 || distinctReservation.Bytes() != 96 {
		t.Fatalf("first owners: distinct child=%p group token=%p distinct token=%p bytes=(%d,%d)",
			distinct.inner, group.retainedReservation, distinct.resourceReservation,
			groupReservation.Bytes(), distinctReservation.Bytes())
	}
	if source.closeCalls != 1 || !group.tableIteratorCleanupPending() ||
		!distinct.tableIteratorCleanupPending() {
		t.Fatalf("first pending state: source closes=%d group pending=%t distinct pending=%t",
			source.closeCalls, group.tableIteratorCleanupPending(), distinct.tableIteratorCleanupPending())
	}

	// Repair Group only. The second root Close must finish Group's refund,
	// detach Group, and leave Distinct's independent reservation for its own
	// later retry. The source Close callback must remain at one invocation.
	if err := groupContext.consumeBytes(64); err != nil {
		t.Fatalf("repair Group ledger: %v", err)
	}
	secondErr := distinct.Close()
	if secondErr == nil || !errors.Is(secondErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("second Distinct.Close=%v, want remaining Distinct refund failure", secondErr)
	}
	if strings.Contains(secondErr.Error(), "group retained reservation release") {
		t.Fatalf("second Close retained completed Group refund diagnostic: %v", secondErr)
	}
	if distinct.inner != nil || group.retainedReservation != nil ||
		distinct.resourceReservation != distinctReservation ||
		groupReservation.Bytes() != 0 || distinctReservation.Bytes() != 96 ||
		source.closeCalls != 1 {
		t.Fatalf("second owners: child=%p group token=%p distinct token=%p bytes=(%d,%d) source=%d",
			distinct.inner, group.retainedReservation, distinct.resourceReservation,
			groupReservation.Bytes(), distinctReservation.Bytes(), source.closeCalls)
	}

	// Repair Distinct independently; no child or Group cleanup may be replayed.
	if err := distinctContext.consumeBytes(96); err != nil {
		t.Fatalf("repair Distinct ledger: %v", err)
	}
	if err := distinct.Close(); err != nil {
		t.Fatalf("third Distinct.Close=%v, want complete recovery", err)
	}
	if distinct.resourceReservation != nil || distinctReservation.Bytes() != 0 ||
		distinctReservation.Context() != nil || distinctContext.BytesConsumed() != 0 ||
		groupReservation.Bytes() != 0 || groupContext.BytesConsumed() != 0 ||
		source.closeCalls != 1 {
		t.Fatalf("recovered owners: distinct token=%p bytes=%d context=%p consumed=%d group bytes=%d consumed=%d source=%d",
			distinct.resourceReservation, distinctReservation.Bytes(), distinctReservation.Context(),
			distinctContext.BytesConsumed(), groupReservation.Bytes(), groupContext.BytesConsumed(), source.closeCalls)
	}
	if err := distinct.Close(); err != nil {
		t.Fatalf("fourth Distinct.Close=%v, want idempotent success", err)
	}
	if source.closeCalls != 1 || distinctContext.BytesConsumed() != 0 || groupContext.BytesConsumed() != 0 {
		t.Fatalf("idempotent Close replayed cleanup: source=%d distinct=%d group=%d",
			source.closeCalls, distinctContext.BytesConsumed(), groupContext.BytesConsumed())
	}
}

package runtime

import (
	"context"
	"errors"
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
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil || !strings.Contains(nextErr.Error(), "pending output reservation release") {
		t.Fatalf("Next after failed Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
	}
	secondErr := iterator.Close()
	if secondErr != nil {
		t.Fatalf("second Close() = %v, want nil after successful refund retry", secondErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
		t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
	}
	if iterator.outputReservation != nil {
		t.Fatal("repeated Close did not release the retained reservation")
	}
	if left.closeCalls != 1 {
		t.Fatalf("left source Close calls after retry = %d, want 1", left.closeCalls)
	}
}


// A retryable local refund must not hide or overwrite an independent source
// Close error. Once the reservation is refunded, only the source error remains.
type joinRetryableCloseErrorIterator struct {
	err error
	calls int
}
func (it *joinRetryableCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) { return Value{}, false, nil }
func (it *joinRetryableCloseErrorIterator) Close() error { it.calls++; return it.err }
// The callback reports a historical diagnostic after completing cleanup.
// The outer Join must retain the error but must not invoke this one-shot Close again.
func (it *joinRetryableCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinCleanupRetryPreservesUpstreamCloseError(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
	if !ctx.releaseBytes(64) { t.Fatal("failed to inject byte-accounting inconsistency") }
	sourceErr := errors.New("join source close failed")
	source := &joinRetryableCloseErrorIterator{err: sourceErr}
	iterator := &streamJoinIterator{left: source, outputReservation: reservation}
	firstErr := iterator.Close()
	if !errors.Is(firstErr, sourceErr) || !strings.Contains(firstErr.Error(), "pending output reservation release") {
		t.Fatalf("first Close = %v, want source and cleanup errors", firstErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, sourceErr) || !strings.Contains(nextErr.Error(), "pending output reservation release") {
		t.Fatalf("Next after failed Close = (ok=%t, err=%v), want both errors", ok, nextErr)
	}
	if err := ctx.consumeBytes(64); err != nil { t.Fatal(err) }
	retryErr := iterator.Close()
	if !errors.Is(retryErr, sourceErr) || strings.Contains(retryErr.Error(), "pending output reservation release") {
		t.Fatalf("Close after refund retry = %v, want only source error", retryErr)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, sourceErr) || strings.Contains(nextErr.Error(), "pending output reservation release") {
		t.Fatalf("Next after refund retry = (ok=%t, err=%v), want only source error", ok, nextErr)
	}
	if source.calls != 1 { t.Fatalf("source Close calls=%d, want 1", source.calls) }
}


// Close must attempt every independent reservation even when an earlier
// token cannot be refunded. A later retry should release only the retained
// owner and must not replay already completed refunds.
func TestStreamJoinCloseAttemptsAllReservationRefunds(t *testing.T) {
	badCtx := NewEvaluationContextWithLimits(nil, 10, 1024)
	bad := newRetainedByteReservation(badCtx)
	if err := bad.Reserve(64); err != nil { t.Fatal(err) }
	if !badCtx.releaseBytes(64) { t.Fatal("failed to inject bad token accounting") }

	goodCtx := NewEvaluationContext()
	good := newRetainedByteReservation(goodCtx)
	if err := good.Reserve(32); err != nil { t.Fatal(err) }
	iterator := &streamJoinIterator{
		outputReservation: bad,
		indexReservation: good,
	}
	firstErr := iterator.Close()
	if firstErr == nil || iterator.outputReservation != bad {
		t.Fatalf("first Close = %v, want failed output refund retained", firstErr)
	}
	if iterator.indexReservation != nil || good.Bytes() != 0 || goodCtx.BytesConsumed() != 0 {
		t.Fatal("later index reservation was not released after earlier refund failure")
	}
	if err := badCtx.consumeBytes(64); err != nil { t.Fatal(err) }
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful remaining refund", err)
	}
	if iterator.outputReservation != nil || bad.Bytes() != 0 || badCtx.BytesConsumed() != 0 {
		t.Fatal("remaining output reservation was not released on retry")
	}
}


// A cleanup error raised while committing the final right-tail row is
// retryable. If Close can refund the live token, it must not become the
// iterator's permanent terminal error.
func TestStreamJoinTailCleanupRetryDoesNotBecomeTerminal(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
	if !ctx.releaseBytes(64) { t.Fatal("failed to inject byte-accounting inconsistency") }
	cleanupErr := errors.New("tail reservation release failed")
	iterator := &streamJoinIterator{
		outputReservation: reservation,
		resourceCleanupErr: cleanupErr,
	}
	// The Next call first reports the cached tail-release error. Its terminal
	// cleanup path retries the reservation and succeeds after ledger repair.
	if err := ctx.consumeBytes(64); err != nil { t.Fatal(err) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, cleanupErr) {
		t.Fatalf("Next = (ok=%t, err=%v), want original tail cleanup error", ok, nextErr)
	}
	if iterator.outputReservation != nil || iterator.closeCleanupErr != nil {
		t.Fatal("Close did not clear the recovered tail reservation")
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
		t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
	}
}


// P10-1961 expands the Join cleanup matrix to every independently owned
// reservation. A failed early refund must not prevent later owners from being
// released, and a subsequent Close must retry only the owners still live.
func TestStreamJoinCloseAttemptsEveryReservationAndRetriesOnlyFailures(t *testing.T) {
	contexts := []*EvaluationContext{
		NewEvaluationContextWithLimits(nil, 10, 1024), // build snapshot
		NewEvaluationContextWithLimits(nil, 10, 1024), // probe-key cache
		NewEvaluationContextWithLimits(nil, 10, 1024), // pending output
		NewEvaluationContextWithLimits(nil, 10, 1024), // hash index
		NewEvaluationContextWithLimits(nil, 10, 1024), // match tracking
	}
	reservations := make([]*retainedByteReservation, len(contexts))
	for i, ctx := range contexts {
		reservations[i] = newRetainedByteReservation(ctx)
		if err := reservations[i].Reserve(int64(16 + i)); err != nil {
			t.Fatalf("reserve owner %d: %v", i, err)
		}
	}
	// Damage two different ledgers so both early cleanup attempts fail.
	for _, i := range []int{0, 1} {
		if !contexts[i].releaseBytes(int64(16 + i)) {
			t.Fatalf("failed to inject accounting inconsistency for owner %d", i)
		}
	}
	left := &joinRetryableCloseErrorIterator{}
	iterator := &streamJoinIterator{
		left: left,
		materializedRightReservation: reservations[0],
		fallbackLeftKeyValuesReservation: reservations[1],
		outputReservation: reservations[2],
		indexReservation: reservations[3],
		matchTrackingReservation: reservations[4],
	}
	firstErr := iterator.Close()
	if firstErr == nil {
		t.Fatal("first Close unexpectedly succeeded with two damaged ledgers")
	}
	if iterator.materializedRightReservation != reservations[0] ||
		iterator.fallbackLeftKeyValuesReservation != reservations[1] {
		t.Fatal("failed reservation owners were not retained for retry")
	}
	for _, i := range []int{2, 3, 4} {
		if reservations[i] != nil && reservations[i].Bytes() != 0 {
			t.Fatalf("successful owner %d retained %d bytes", i, reservations[i].Bytes())
		}
		if contexts[i].BytesConsumed() != 0 {
			t.Fatalf("successful owner %d left %d context bytes", i, contexts[i].BytesConsumed())
		}
	}
	if left.calls != 1 {
		t.Fatalf("upstream Close calls after first attempt=%d, want 1", left.calls)
	}

	for _, i := range []int{0, 1} {
		if err := contexts[i].consumeBytes(int64(16 + i)); err != nil {
			t.Fatalf("repair owner %d ledger: %v", i, err)
		}
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry after ledger repair: %v", err)
	}
	for i, reservation := range reservations {
		if reservation.Bytes() != 0 {
			t.Fatalf("owner %d retains %d bytes after retry", i, reservation.Bytes())
		}
		if contexts[i].BytesConsumed() != 0 {
			t.Fatalf("owner %d context retains %d bytes after retry", i, contexts[i].BytesConsumed())
		}
	}
	if iterator.materializedRightReservation != nil ||
		iterator.fallbackLeftKeyValuesReservation != nil ||
		iterator.outputReservation != nil ||
		iterator.indexReservation != nil ||
		iterator.matchTrackingReservation != nil {
		t.Fatal("successful retry left a reservation owner attached to Join")
	}
	if left.calls != 1 {
		t.Fatalf("upstream Close calls after retry=%d, want exactly once", left.calls)
	}
}


// P10-1984 exercises staggered recovery: one failed reservation is repaired
// while another remains invalid. Each Close retry must release every owner it
// can, retain only the still-failing token, and report only the live failure.
func TestStreamJoinCloseSupportsStaggeredReservationRecovery(t *testing.T) {
	contexts := []*EvaluationContext{
		NewEvaluationContextWithLimits(nil, 10, 1024),
		NewEvaluationContextWithLimits(nil, 10, 1024),
		NewEvaluationContext(),
	}
	reservations := make([]*retainedByteReservation, len(contexts))
		for i, ctx := range contexts {
			reservations[i] = newRetainedByteReservation(ctx)
			if err := reservations[i].Reserve(int64(40 + i)); err != nil {
				t.Fatalf("reserve %d: %v", i, err)
			}
		}
	for i := 0; i < 2; i++ {
		if !contexts[i].releaseBytes(int64(40 + i)) {
			t.Fatalf("damage ledger %d", i)
		}
	}
	iterator := &streamJoinIterator{
		materializedRightReservation: reservations[0],
		outputReservation: reservations[1],
		indexReservation: reservations[2],
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "build snapshot reservation release") ||
		!strings.Contains(firstErr.Error(), "pending output reservation release") {
		t.Fatalf("first Close=%v, want both independent failures", firstErr)
	}
	if iterator.indexReservation != nil || contexts[2].BytesConsumed() != 0 {
		t.Fatal("independent healthy index reservation was not released")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join must remain cleanup-pending while both failed owners remain")
	}

	if err := contexts[0].consumeBytes(40); err != nil {
		t.Fatalf("repair build ledger: %v", err)
	}
	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "pending output reservation release") ||
		strings.Contains(secondErr.Error(), "build snapshot reservation release") {
		t.Fatalf("second Close=%v, want only pending output failure", secondErr)
	}
	if iterator.materializedRightReservation != nil || reservations[0].Bytes() != 0 || contexts[0].BytesConsumed() != 0 {
		t.Fatal("recovered build snapshot was not detached and refunded")
	}
	if iterator.outputReservation != reservations[1] || reservations[1].Bytes() != 41 {
		t.Fatal("still-failing output reservation was not retained intact")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join cleared cleanup-pending state while output reservation remains")
	}

	if err := contexts[1].consumeBytes(41); err != nil {
		t.Fatalf("repair output ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("final Close=%v, want all cleanup complete", err)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("Join still reports pending cleanup after all staged retries succeeded")
	}
	for i, ctx := range contexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retains %d bytes after final retry", i, got)
		}
	}
	if iterator.materializedRightReservation != nil || iterator.outputReservation != nil || iterator.indexReservation != nil {
		t.Fatal("final retry left reservation ownership attached")
	}
}


func TestStreamJoinIteratorObservesCancellationAfterClose(t *testing.T) {
	iterator := &streamJoinIterator{}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	evaluation := NewEvaluationContextWithLimits(hostContext, 10, 1024)
	if _, ok, err := iterator.Next(evaluation); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next() after Close = (ok=%v, err=%v), want context cancellation", ok, err)
	}
}

type joinRetryableCloseIterator struct {
	calls int
	failures int
	cause error
}

func (it *joinRetryableCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *joinRetryableCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return it.cause
	}
	return nil
}

func (it *joinRetryableCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestStreamJoinRetainsPendingNestedEqualityCleanupOwnership(t *testing.T) {
	cleanupErr := errors.New("nested join equality cleanup pending")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	child := &retryableEqualityCloseIterator{closeErr: cleanupErr}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: reservation,
	}
	iterator := &streamJoinIterator{pendingEquality: equality}

	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join did not report nested equality cleanup ownership before Close")
	}
	firstErr := iterator.Close()
	if !errors.Is(firstErr, cleanupErr) {
		t.Fatalf("first Close = %v, want nested equality cleanup error", firstErr)
	}
	if iterator.pendingEquality != equality || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join discarded nested equality state while its child cleanup remained pending")
	}
	if child.calls != 1 || !child.pending || ctx.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("first cleanup state: calls=%d pending=%t bytes=%d", child.calls, child.pending, ctx.BytesConsumed())
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, cleanupErr) {
		t.Fatalf("Next after failed Close = (ok=%t, err=%v), want pending equality diagnostic", ok, nextErr)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful nested cleanup", err)
	}
	if iterator.pendingEquality != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("Join retained nested equality ownership after successful retry")
	}
	if child.calls != 2 || child.pending || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup state: calls=%d pending=%t reservation=%d context=%d",
			child.calls, child.pending, reservation.Bytes(), ctx.BytesConsumed())
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
		t.Fatalf("Next after successful cleanup = (ok=%t, err=%v), want clean EOF", ok, nextErr)
	}
}

func TestStreamJoinCloseDoesNotCacheRetryableChildCleanupError(t *testing.T) {
	cleanupErr := errors.New("probe source close refund pending")
	left := &joinRetryableCloseIterator{failures: 1, cause: cleanupErr}
	iterator := &streamJoinIterator{left: left}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, cleanupErr) {
		t.Fatalf("first Close() = %v, want retryable child cleanup error", firstErr)
	}
	if iterator.left != left || !iterator.tableIteratorCleanupPending() {
		t.Fatal("Join lost child ownership after retryable Close failure")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want no cleanup failure", err)
	}
	if iterator.left != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("Join retained child ownership after successful retry")
	}
	if left.calls != 2 {
		t.Fatalf("child Close calls = %d, want exactly 2", left.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent Close() = %v, want no cleanup failure", err)
	}
	if left.calls != 2 {
		t.Fatalf("idempotent Close replayed child cleanup: calls=%d", left.calls)
	}
}

// A closed Join must keep reporting a pending nested equality cleanup even
// when the caller context is cancelled. Once cleanup is retried successfully,
// the clean closed iterator must still observe caller cancellation.
func TestStreamJoinClosedNextPrioritizesPendingEqualityCleanupBeforeCancellation(t *testing.T) {
	cleanupErr := errors.New("nested join equality cleanup pending before cancellation")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	child := &retryableEqualityCloseIterator{closeErr: cleanupErr}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: reservation,
	}
	iterator := &streamJoinIterator{pendingEquality: equality}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close = %v, want pending equality cleanup", err)
	}
	if child.calls != 1 || !iterator.tableIteratorCleanupPending() {
		t.Fatalf("first cleanup: child calls=%d pending=%t", child.calls, iterator.tableIteratorCleanupPending())
	}

	hostContext, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(hostContext)
	_, ok, firstNextErr := iterator.Next(cancelled)
	if ok || !errors.Is(firstNextErr, cleanupErr) {
		t.Fatalf("closed Next with cancellation = (ok=%t, err=%v), want pending equality cleanup", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(cancelled)
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next error = %v, want stable cached error identity %v", repeatedNextErr, firstNextErr)
	}
	if errors.Is(iterator.closedResultErr, context.Canceled) {
		t.Fatalf("closed result cached caller cancellation ahead of pending cleanup: %v", iterator.closedResultErr)
	}
	if child.calls != 1 {
		t.Fatalf("closed Next retried cleanup unexpectedly: child Close calls=%d", child.calls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful equality cleanup", err)
	}
	if iterator.tableIteratorCleanupPending() || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatal("successful retry retained nested equality cleanup ownership")
	}
	if child.calls != 2 {
		t.Fatalf("child Close calls after retry=%d, want 2", child.calls)
	}
	if _, ok, err := iterator.Next(cancelled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("clean closed Next with cancellation = (ok=%t, err=%v), want context cancellation", ok, err)
	}
}

type joinEqualityDiagnosticRetryIterator struct {
	calls    int
	pending  bool
	firstErr error
	retryErr error
}

func (it *joinEqualityDiagnosticRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *joinEqualityDiagnosticRetryIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.firstErr
	}
	it.pending = false
	return it.retryErr
}

func (it *joinEqualityDiagnosticRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// Join must retain both nested equality and output reservation ownership after
// a failed cleanup attempt. A completed equality retry diagnostic must survive
// the successful output refund without preserving the transient first failure.
func TestStreamJoinCachesEqualityRetryDiagnosticAcrossOutputReservationRecovery(t *testing.T) {
	ctx := NewEvaluationContext()
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	// Keep the output reservation on an independent accounting ledger so
	// fault-injecting its refund cannot consume bytes owned by the equality
	// checkpoint (or accidentally make the output refund succeed).
	outputContext := NewEvaluationContext()
	outputReservation := newRetainedByteReservation(outputContext)
	if err := outputReservation.Reserve(16); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !outputContext.releaseBytes(16) {
		t.Fatal("failed to prepare output reservation refund fault")
	}

	firstFailure := errors.New("Join nested equality cleanup pending")
	retryDiagnostic := errors.New("Join nested equality cleanup completed with diagnostic")
	child := &joinEqualityDiagnosticRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	equality := &valueEqualityState{
		pending:            []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: equalityReservation,
	}
	iterator := &streamJoinIterator{
		pendingEquality:   equality,
		outputReservation: outputReservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, firstFailure) ||
		!strings.Contains(firstErr.Error(), "join pending output reservation release") {
		t.Fatalf("first Close() = %v, want equality and output-refund failures", firstErr)
	}
	if iterator.pendingEquality != equality || iterator.outputReservation != outputReservation ||
		!child.pending || child.calls != 1 {
		t.Fatalf("first cleanup ownership: equality=%p output=%p pending=%t calls=%d",
			iterator.pendingEquality, iterator.outputReservation, child.pending, child.calls)
	}

	if err := outputContext.consumeBytes(16); err != nil {
		t.Fatalf("restore output accounting: %v", err)
	}
	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed equality diagnostic", secondErr)
	}
	if errors.Is(secondErr, firstFailure) ||
		strings.Contains(secondErr.Error(), "join pending output reservation release") {
		t.Fatalf("retry Close() retained transient failures: %v", secondErr)
	}
	if iterator.pendingEquality != nil || iterator.outputReservation != nil ||
		child.pending || child.calls != 2 || equalityReservation.Bytes() != 0 ||
		outputReservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup: equality=%p output=%p pending=%t calls=%d equalityBytes=%d outputBytes=%d context=%d",
			iterator.pendingEquality, iterator.outputReservation, child.pending, child.calls,
			equalityReservation.Bytes(), outputReservation.Bytes(), ctx.BytesConsumed())
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("terminal Close() = %v, want cached completed equality diagnostic", err)
	}
	if child.calls != 2 {
		t.Fatalf("terminal Close() replayed equality cleanup: calls=%d, want 2", child.calls)
	}
}

// Closed Next must replay a pending nested equality cleanup diagnostic without
// attempting cleanup itself. After explicit Close completes the retry, both
// Close and Next must expose the completed diagnostic consistently.
func TestStreamJoinClosedNextReplaysEqualityCleanupDiagnosticAcrossRetry(t *testing.T) {
	cleanupFailure := errors.New("nested equality cleanup still pending")
	retryDiagnostic := errors.New("nested equality cleanup completed with diagnostic")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	child := &joinEqualityDiagnosticRetryIterator{
		pending:  true,
		firstErr: cleanupFailure,
		retryErr: retryDiagnostic,
	}
	equality := &valueEqualityState{
		pending:            []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: reservation,
	}
	iterator := &streamJoinIterator{pendingEquality: equality}

	if err := iterator.Close(); !errors.Is(err, cleanupFailure) {
		t.Fatalf("first Close() = %v, want pending equality cleanup failure", err)
	}
	_, ok, firstNextErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstNextErr, cleanupFailure) {
		t.Fatalf("first closed Next() = (ok=%t, err=%v), want pending cleanup diagnostic", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next() error = %v, want stable error identity %v", repeatedNextErr, firstNextErr)
	}
	if child.calls != 1 || iterator.pendingEquality != equality ||
		reservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("closed Next retried or lost cleanup ownership: calls=%d equality=%p bytes=%d",
			child.calls, iterator.pendingEquality, reservation.Bytes())
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed equality diagnostic", err)
	}
	if errors.Is(iterator.closedResultErr, cleanupFailure) ||
		iterator.pendingEquality != nil || child.calls != 2 ||
		reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("completed cleanup state: cached=%v equality=%p calls=%d reservation=%d context=%d",
			iterator.closedResultErr, iterator.pendingEquality, child.calls,
			reservation.Bytes(), ctx.BytesConsumed())
	}
	_, ok, finalNextErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(finalNextErr, retryDiagnostic) {
		t.Fatalf("closed Next after retry = (ok=%t, err=%v), want completed diagnostic", ok, finalNextErr)
	}
	if finalNextErr != iterator.closedResultErr {
		t.Fatalf("closed Next error identity = %p, cached result = %p", finalNextErr, iterator.closedResultErr)
	}
	if child.calls != 2 {
		t.Fatalf("closed Next replayed child cleanup: calls=%d, want 2", child.calls)
	}
}

// The probe source and a nested Equality cursor are independent cleanup
// owners. Join must retain both when the output reservation refund also fails,
// then preserve both completed retry diagnostics after all three recover.
func TestStreamJoinCachesSourceAndEqualityRetryDiagnosticsAcrossOutputReservationRecovery(t *testing.T) {
	equalityCtx := NewEvaluationContext()
	outputCtx := NewEvaluationContext()
	equalityReservation := newRetainedByteReservation(equalityCtx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	outputReservation := newRetainedByteReservation(outputCtx)
	if err := outputReservation.Reserve(24); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !outputCtx.releaseBytes(24) {
		t.Fatal("failed to prepare output reservation refund fault")
	}

	sourceFailure := errors.New("Join source cleanup remains pending")
	sourceDiagnostic := errors.New("Join source cleanup completed with diagnostic")
	source := &p24505EOFProbeDiagnosticRetryIterator{
		pending:  true,
		firstErr: sourceFailure,
		retryErr: sourceDiagnostic,
	}
	equalityFailure := errors.New("Join nested Equality cleanup remains pending")
	equalityDiagnostic := errors.New("Join nested Equality cleanup completed with diagnostic")
	equalityChild := &joinEqualityDiagnosticRetryIterator{
		pending:  true,
		firstErr: equalityFailure,
		retryErr: equalityDiagnostic,
	}
	equality := &valueEqualityState{
		pending:            []valueEqualityPair{{leftTableIterator: equalityChild}},
		pendingReservation: equalityReservation,
	}
	iterator := &streamJoinIterator{
		left:              source,
		pendingEquality:   equality,
		outputReservation: outputReservation,
	}

	firstErr := iterator.Close()
	for _, cause := range []error{sourceFailure, equalityFailure} {
		if !errors.Is(firstErr, cause) {
			t.Errorf("first Close() = %v, want source/equality failure %v", firstErr, cause)
		}
	}
	if !strings.Contains(firstErr.Error(), "join pending output reservation release") {
		t.Fatalf("first Close() = %v, want output reservation refund failure", firstErr)
	}
	if iterator.left != source || iterator.pendingEquality != equality ||
		!source.pending || !equalityChild.pending || source.closeCalls != 1 ||
		equalityChild.calls != 1 || iterator.outputReservation != outputReservation {
		t.Fatalf("first cleanup owners: source=%p equality=%p output=%p sourcePending=%t equalityPending=%t sourceCalls=%d equalityCalls=%d",
			iterator.left, iterator.pendingEquality, iterator.outputReservation,
			source.pending, equalityChild.pending, source.closeCalls, equalityChild.calls)
	}

	if err := outputCtx.consumeBytes(24); err != nil {
		t.Fatalf("restore output accounting: %v", err)
	}
	secondErr := iterator.Close()
	for _, diagnostic := range []error{sourceDiagnostic, equalityDiagnostic} {
		if !errors.Is(secondErr, diagnostic) {
			t.Errorf("retry Close() = %v, want completed diagnostic %v", secondErr, diagnostic)
		}
	}
	for _, transient := range []error{sourceFailure, equalityFailure} {
		if errors.Is(secondErr, transient) {
			t.Errorf("retry Close() retained transient failure %v: %v", transient, secondErr)
		}
	}
	if strings.Contains(secondErr.Error(), "join pending output reservation release") {
		t.Errorf("retry Close() retained output refund failure: %v", secondErr)
	}
	if iterator.left != nil || iterator.pendingEquality != nil || iterator.outputReservation != nil ||
		source.pending || equalityChild.pending || source.closeCalls != 2 ||
		equalityChild.calls != 2 || equalityReservation.Bytes() != 0 ||
		outputReservation.Bytes() != 0 || equalityCtx.BytesConsumed() != 0 || outputCtx.BytesConsumed() != 0 {
		t.Fatalf("recovered owners: source=%p equality=%p output=%p sourcePending=%t equalityPending=%t calls=%d/%d bytes=%d/%d context=%d",
			iterator.left, iterator.pendingEquality, iterator.outputReservation,
			source.pending, equalityChild.pending, source.closeCalls, equalityChild.calls,
			equalityReservation.Bytes(), outputReservation.Bytes(), equalityCtx.BytesConsumed()+outputCtx.BytesConsumed())
	}
	if err := iterator.Close(); !errors.Is(err, sourceDiagnostic) ||
		!errors.Is(err, equalityDiagnostic) {
		t.Fatalf("terminal Close() = %v, want both cached completed diagnostics", err)
	}
	if source.closeCalls != 2 || equalityChild.calls != 2 {
		t.Fatalf("terminal Close replayed cleanup: source=%d equality=%d, want 2/2",
			source.closeCalls, equalityChild.calls)
	}
}

type joinStagedCleanupDiagnosticIterator struct {
	calls      int
	completeAt int
	pending    bool
	firstErr   error
	retryErr   error
}

func (it *joinStagedCleanupDiagnosticIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *joinStagedCleanupDiagnosticIterator) Close() error {
	it.calls++
	if it.calls >= it.completeAt {
		it.pending = false
		return it.retryErr
	}
	return it.firstErr
}

func (it *joinStagedCleanupDiagnosticIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// Independent cleanup owners can finish on different Close attempts. A
// completed source diagnostic must survive while Equality and output refund
// remain pending, without retrying the already-detached source.
func TestStreamJoinPreservesCompletedSourceDiagnosticAcrossStaggeredEqualityAndOutputRetries(t *testing.T) {
	ctx := NewEvaluationContext()
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}
	// Keep the output refund fault on an independent ledger. Sharing ctx
	// would let the output token consume bytes owned by the still-pending
	// Equality reservation and hide the intended failure.
	outputCtx := NewEvaluationContext()
	outputReservation := newRetainedByteReservation(outputCtx)
	if err := outputReservation.Reserve(24); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !outputCtx.releaseBytes(24) {
		t.Fatal("failed to prepare output reservation refund fault")
	}

	sourceFailure := errors.New("staged source cleanup remains pending")
	sourceDiagnostic := errors.New("staged source cleanup completed with diagnostic")
	source := &joinStagedCleanupDiagnosticIterator{
		pending: true, completeAt: 2, firstErr: sourceFailure, retryErr: sourceDiagnostic,
	}
	equalityFailure := errors.New("staged Equality cleanup remains pending")
	equalityDiagnostic := errors.New("staged Equality cleanup completed with diagnostic")
	equalityChild := &joinStagedCleanupDiagnosticIterator{
		pending: true, completeAt: 3, firstErr: equalityFailure, retryErr: equalityDiagnostic,
	}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
		pendingReservation: equalityReservation,
	}
	iterator := &streamJoinIterator{
		left: source, pendingEquality: equality, outputReservation: outputReservation,
	}

	firstErr := iterator.Close()
	for _, want := range []error{sourceFailure, equalityFailure} {
		if !errors.Is(firstErr, want) {
			t.Errorf("first Close() = %v, want %v", firstErr, want)
		}
	}
	if !strings.Contains(firstErr.Error(), "join pending output reservation release") {
		t.Fatalf("first Close() = %v, want output refund failure", firstErr)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, sourceDiagnostic) || !errors.Is(secondErr, equalityFailure) ||
		!strings.Contains(secondErr.Error(), "join pending output reservation release") {
		t.Fatalf("second Close() = %v, want completed source diagnostic plus pending Equality/output failures", secondErr)
	}
	if errors.Is(secondErr, sourceFailure) || iterator.left != nil ||
		iterator.pendingEquality != equality || iterator.outputReservation != outputReservation ||
		source.calls != 2 || equalityChild.calls != 2 ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("second-attempt ownership: source=%p equality=%p output=%p calls=%d/%d equalityBytes=%d err=%v",
			iterator.left, iterator.pendingEquality, iterator.outputReservation,
			source.calls, equalityChild.calls, equalityReservation.Bytes(), secondErr)
	}

	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, sourceDiagnostic) || !errors.Is(thirdErr, equalityDiagnostic) ||
		!strings.Contains(thirdErr.Error(), "join pending output reservation release") {
		t.Fatalf("third Close() = %v, want both diagnostics plus output refund failure", thirdErr)
	}
	if iterator.left != nil || iterator.pendingEquality != nil ||
		iterator.outputReservation != outputReservation || source.calls != 2 ||
		equalityChild.calls != 3 || equalityReservation.Bytes() != 0 {
		t.Fatalf("third-attempt ownership: source=%p equality=%p output=%p calls=%d/%d equalityBytes=%d",
			iterator.left, iterator.pendingEquality, iterator.outputReservation,
			source.calls, equalityChild.calls, equalityReservation.Bytes())
	}

	if err := outputCtx.consumeBytes(24); err != nil {
		t.Fatalf("restore output accounting: %v", err)
	}
	finalErr := iterator.Close()
	if !errors.Is(finalErr, sourceDiagnostic) || !errors.Is(finalErr, equalityDiagnostic) ||
		strings.Contains(finalErr.Error(), "join pending output reservation release") {
		t.Fatalf("final Close() = %v, want both completed diagnostics without transient refund failure", finalErr)
	}
	if iterator.outputReservation != nil || outputReservation.Bytes() != 0 ||
		ctx.BytesConsumed() != 0 || outputCtx.BytesConsumed() != 0 || source.calls != 2 || equalityChild.calls != 3 {
		t.Fatalf("final cleanup: output=%p bytes=%d equalityContext=%d outputContext=%d calls=%d/%d",
			iterator.outputReservation, outputReservation.Bytes(), ctx.BytesConsumed(), outputCtx.BytesConsumed(),
			source.calls, equalityChild.calls)
	}
	if err := iterator.Close(); !errors.Is(err, sourceDiagnostic) ||
		!errors.Is(err, equalityDiagnostic) || source.calls != 2 || equalityChild.calls != 3 {
		t.Fatalf("terminal Close() = %v, calls=%d/%d; want cached diagnostics without retries",
			err, source.calls, equalityChild.calls)
	}
}

type joinCleanupStatePanicOnceIterator struct {
	closeCalls int
	stateCalls int
	firstErr   error
	retryErr   error
}

func (it *joinCleanupStatePanicOnceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *joinCleanupStatePanicOnceIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	return it.retryErr
}

func (it *joinCleanupStatePanicOnceIterator) tableIteratorCleanupPending() bool {
	it.stateCalls++
	if it.stateCalls == 1 {
		panic("cleanup state temporarily unavailable")
	}
	return false
}

// A panic while querying a child's optional cleanup state must conservatively
// preserve ownership for retry. Once the query succeeds, only the completed
// retry diagnostic is cached; the attempt-local state-query panic is cleared.
func TestStreamJoinRetainsChildWhenCleanupStateProbePanics(t *testing.T) {
	firstFailure := errors.New("Join child cleanup remains pending")
	retryDiagnostic := errors.New("Join child cleanup completed with diagnostic")
	child := &joinCleanupStatePanicOnceIterator{
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &streamJoinIterator{left: child}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, firstFailure) ||
		!strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("first Close() = %v, want child failure and cleanup-state panic diagnostic", firstErr)
	}
	if iterator.left != child || child.closeCalls != 1 || child.stateCalls != 1 {
		t.Fatalf("first cleanup state: child=%p calls=%d stateQueries=%d",
			iterator.left, child.closeCalls, child.stateCalls)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed child diagnostic", secondErr)
	}
	if errors.Is(secondErr, firstFailure) ||
		strings.Contains(secondErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("retry Close() retained transient cleanup failure: %v", secondErr)
	}
	if iterator.left != nil || child.closeCalls != 2 || child.stateCalls != 2 {
		t.Fatalf("retry cleanup state: child=%p calls=%d stateQueries=%d",
			iterator.left, child.closeCalls, child.stateCalls)
	}
	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) ||
		child.closeCalls != 2 || child.stateCalls != 2 {
		t.Fatalf("terminal Close() = %v, calls=%d stateQueries=%d; want cached diagnostic without replay",
			err, child.closeCalls, child.stateCalls)
	}
}


// A panic in the optional child cleanup-state probe and a separate failed
// reservation refund must retain independent owners until each can recover.
func TestStreamJoinRetainsChildWhenCleanupStateProbePanicsAlongsideReservationRetry(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to prepare output reservation refund fault")
	}

	firstFailure := errors.New("Join child cleanup pending during state probe panic")
	retryDiagnostic := errors.New("Join child cleanup completed after state probe panic")
	child := &joinCleanupStatePanicOnceIterator{
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &streamJoinIterator{
		left:              child,
		outputReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, firstFailure) ||
		!strings.Contains(firstErr.Error(), "cleanup-state query panicked") ||
		!strings.Contains(firstErr.Error(), "join pending output reservation release") {
		t.Fatalf("first Close() = %v, want child, probe-panic, and reservation diagnostics", firstErr)
	}
	if iterator.left != child || child.closeCalls != 1 || child.stateCalls != 1 ||
		iterator.outputReservation != reservation || reservation.Bytes() != 64 {
		t.Fatalf("first cleanup owners: child=%p calls=%d probes=%d reservation=%p bytes=%d",
			iterator.left, child.closeCalls, child.stateCalls,
			iterator.outputReservation, reservation.Bytes())
	}

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("restore output accounting: %v", err)
	}
	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed child diagnostic", secondErr)
	}
	if errors.Is(secondErr, firstFailure) ||
		strings.Contains(secondErr.Error(), "cleanup-state query panicked") ||
		strings.Contains(secondErr.Error(), "join pending output reservation release") {
		t.Fatalf("retry Close() retained transient cleanup failures: %v", secondErr)
	}
	if iterator.left != nil || child.closeCalls != 2 || child.stateCalls != 2 ||
		iterator.outputReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup owners: child=%p calls=%d probes=%d reservation=%p bytes=%d context=%p consumed=%d",
			iterator.left, child.closeCalls, child.stateCalls,
			iterator.outputReservation, reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
	}

	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, retryDiagnostic) ||
		child.closeCalls != 2 || child.stateCalls != 2 {
		t.Fatalf("terminal Close() = %v, calls=%d probes=%d; want cached diagnostic without replay",
			thirdErr, child.closeCalls, child.stateCalls)
	}
}

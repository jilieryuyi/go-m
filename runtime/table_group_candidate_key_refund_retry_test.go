package runtime

import (
	"errors"
	"testing"
)

type p2004GroupCandidateSource struct {
	nextCalls int
	closeCalls int
	nextErr error
}

func (it *p2004GroupCandidateSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *p2004GroupCandidateSource) Close() error {
	it.closeCalls++
	return nil
}

func (it *p2004GroupCandidateSource) tableIteratorCleanupPending() bool { return false }

func TestLocalGroupCandidateKeyRefundFailureRetriesBeforeSourceAdvance(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	retainedBytes, err := tableRetainedRowBytes(1)
	if err != nil {
		t.Fatalf("tableRetainedRowBytes: %v", err)
	}
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject candidate-key accounting mismatch")
	}

	readFailure := errors.New("candidate retry source read failure")
	source := &p2004GroupCandidateSource{nextErr: readFailure}
	iterator := &localGroupStreamingIterator{
		inner: source,
		active: true,
		activeKeys: []Value{NumberFromInt64(7)},
		activeRows: []Value{NullValue(), NullValue()},
		candidateKeys: []Value{NumberFromInt64(7)},
		candidateKeyBytes: retainedBytes,
		candidateKeysReady: true,
		retainedReservation: reservation,
		resourceContext: ctx,
	}

	_, ok, firstErr := iterator.Next(ctx)
	if ok || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Next=(ok=%t, err=%v), want retained-resource cleanup failure", ok, firstErr)
	}
	if source.nextCalls != 0 {
		t.Fatalf("source advanced %d times after failed refund, want 0", source.nextCalls)
	}
	if iterator.retainedReservation != reservation || iterator.candidateKeyBytes != retainedBytes || !iterator.candidateKeysReady {
		t.Fatal("failed candidate-key refund lost its reservation or retry checkpoint")
	}

	// Repeated failure must remain retryable and must not advance the source,
	// discard the reservation, or close the child prematurely.
	_, ok, repeatedErr := iterator.Next(ctx)
	if ok || !errors.Is(repeatedErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("repeated Next=(ok=%t, err=%v), want retained-resource cleanup failure", ok, repeatedErr)
	}
	if source.nextCalls != 0 || source.closeCalls != 0 {
		t.Fatalf("source calls after repeated refund failure: Next=%d Close=%d, want 0/0", source.nextCalls, source.closeCalls)
	}
	if iterator.retainedReservation != reservation || iterator.candidateKeyBytes != retainedBytes {
		t.Fatal("repeated refund failure lost reservation ownership")
	}

	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	_, ok, retryErr := iterator.Next(ctx)
	if ok || !errors.Is(retryErr, readFailure) {
		t.Fatalf("retry Next=(ok=%t, err=%v), want source read failure after refund recovery", ok, retryErr)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls=%d, want exactly 1 after refund recovery", source.nextCalls)
	}
	if iterator.candidateKeysReady || iterator.candidateKeyBytes != 0 {
		t.Fatal("successful refund retry retained stale candidate-key state")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("retained bytes after cleanup=%d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls)
	}
}


func TestLocalGroupCandidateKeyCloseRetriesAfterRefundFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	retainedBytes, err := tableRetainedRowBytes(1)
	if err != nil {
		t.Fatalf("tableRetainedRowBytes: %v", err)
	}
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject candidate-key accounting mismatch")
	}

	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner:               source,
		active:              true,
		activeKeys:          []Value{NumberFromInt64(7)},
		activeRows:          []Value{NullValue()},
		candidateKeys:       []Value{NumberFromInt64(7)},
		candidateKeyBytes:   retainedBytes,
		candidateKeysReady:  true,
		retainedReservation: reservation,
		resourceContext:    ctx,
	}

	if _, ok, err := iterator.Next(ctx); ok || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next with inconsistent candidate-key ledger = (ok=%t, err=%v), want retryable refund failure", ok, err)
	}
	if source.nextCalls != 0 || source.closeCalls != 0 ||
		iterator.retainedReservation != reservation || iterator.candidateKeyBytes != retainedBytes {
		t.Fatalf("failed key refund changed lifecycle: source Next/Close=%d/%d token=%p key bytes=%d",
			source.nextCalls, source.closeCalls, iterator.retainedReservation, iterator.candidateKeyBytes)
	}

	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close = %v, want retained-reservation release failure", firstCloseErr)
	}
	if iterator.retainedReservation != reservation || reservation.Context() != ctx ||
		reservation.Bytes() != retainedBytes || source.closeCalls != 1 {
		t.Fatalf("after failed Close: token=%p owner=%p bytes=%d source closes=%d",
			iterator.retainedReservation, reservation.Context(), reservation.Bytes(), source.closeCalls)
	}

	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair context ledger: %v", err)
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf(
			"recovered Close = %v, want stable historical cleanup diagnostic (history=%v recovery=%t candidateHistory=%t everFailed=%t token=%p source=%p)",
			err, iterator.reservationReleaseHistoryErr, iterator.reservationRecoveryDiagnosticRequired,
			iterator.reservationCandidateKeyHistoryRequired, iterator.reservationReleaseEverFailed,
			iterator.retainedReservation, iterator.inner,
		)
	}
	if iterator.retainedReservation != nil || reservation.Context() != nil ||
		reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 || source.closeCalls != 1 {
		t.Fatalf("after recovery: token=%p owner=%p bytes=%d context bytes=%d source closes=%d",
			iterator.retainedReservation, reservation.Context(), reservation.Bytes(),
			ctx.BytesConsumed(), source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("repeated Close = %v, want stable historical cleanup diagnostic", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("repeated Close replayed source cleanup: calls=%d, want 1", source.closeCalls)
	}
}

// P10-3485 verifies that Group keeps the source-row release checkpoint when
// the child validator cannot refund its published owned-row reservation.
// Retrying the charge must retry that exact refund without pulling a second row.
func TestLocalGroupSourceRowRefundFailureRetriesBeforeCandidateAdvance(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	source := &p8203GroupCloseSource{
		row: mustRecord(t, RecordField{Name: "key", Value: TextValue("north")}),
	}
	child := &validatingTableIterator{
		inner: source,
		columns: []TableColumn{{Name: "key", TypeName: "text"}},
		normalizeRows: true,
	}
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(24); err != nil {
		t.Fatalf("reserve Group candidate checkpoint: %v", err)
	}
	group := &localGroupStreamingIterator{
		inner:               child,
		keys:                []string{"key"},
		retainedReservation: groupReservation,
		candidateCharged:    true,
		resourceContext:     ctx,
	}

	if err := group.pullCandidate(ctx); err != nil {
		t.Fatalf("pullCandidate: %v", err)
	}
	if source.nextCalls != 1 || !group.hasCandidate || !group.candidateSourceRowPendingRelease {
		t.Fatalf("candidate checkpoint: source reads=%d hasCandidate=%t pendingRelease=%t",
			source.nextCalls, group.hasCandidate, group.candidateSourceRowPendingRelease)
	}
	if child.publishedRowReservation == nil || child.publishedRowReservation.Bytes() <= 0 {
		t.Fatal("child did not retain its published owned-row reservation")
	}
	publishedBytes := child.publishedRowReservation.Bytes()
	// Redirect only the child's published-row token to an empty ledger.
	// This deterministically makes that token's Release fail without relying
	// on aggregate context accounting or allowing Group's own checkpoint charge
	// to mask the injected deficit.
	emptyContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	child.publishedRowReservation.mu.Lock()
	child.publishedRowReservation.context = emptyContext
	child.publishedRowReservation.mu.Unlock()

	firstErr := group.chargeCandidate(ctx)
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first chargeCandidate=%v, want retryable child-row refund failure", firstErr)
	}
	if !group.candidateCharged || !group.candidateSourceRowPendingRelease ||
		child.publishedRowReservation == nil || child.publishedRowReservation.Bytes() != publishedBytes {
		t.Fatal("failed child-row refund lost Group checkpoint or child reservation")
	}
	if source.nextCalls != 1 {
		t.Fatalf("source reads after failed child-row refund=%d, want 1", source.nextCalls)
	}

	child.publishedRowReservation.mu.Lock()
	child.publishedRowReservation.context = ctx
	child.publishedRowReservation.mu.Unlock()
	if err := group.chargeCandidate(ctx); err != nil {
		t.Fatalf("retry chargeCandidate after ledger repair: %v", err)
	}
	if group.candidateSourceRowPendingRelease || child.publishedRowReservation != nil {
		t.Fatal("successful retry retained the source-row release checkpoint")
	}
	if source.nextCalls != 1 {
		t.Fatalf("source reads after successful release retry=%d, want still 1", source.nextCalls)
	}
	if err := group.Close(); err != nil {
		t.Fatalf("Group Close: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after Group cleanup=%d, want 0", got)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

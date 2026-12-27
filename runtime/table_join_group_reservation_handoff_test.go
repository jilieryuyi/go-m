package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// P10-2007 exercises a retryable Group reservation refund through the
// streaming Join cleanup boundary. Join must keep the left child attached
// while Group still owns the failed refund, then detach it after repair.
func TestJoinRetainsGroupUntilRetainedReservationRefundCompletes(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(112); err != nil {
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
	join := &streamJoinIterator{left: group}

	firstErr := join.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Join.Close=%v, want Group retained-resource cleanup failure", firstErr)
	}
	if join.left != group || group.retainedReservation != reservation {
		t.Fatal("Join detached Group or Group lost its failed reservation owner")
	}
	if !join.tableIteratorCleanupPending() || !group.tableIteratorCleanupPending() {
		t.Fatal("pending Group refund was not propagated through Join")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want exactly 1", source.closeCalls)
	}

	// Restore accounting and retry from the outermost owner. The Group should
	// finish its local refund without replaying its completed source cleanup.
	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate byte balance: %v", err)
	}
	if err := join.Close(); err != nil {
		t.Fatalf("Join.Close after refund repair: %v", err)
	}
	if join.left != nil || group.retainedReservation != nil {
		t.Fatal("successful retry retained the Group child or reservation")
	}
	if join.tableIteratorCleanupPending() || group.tableIteratorCleanupPending() {
		t.Fatal("completed cleanup still reports pending ownership")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after retry=%d, want still 1", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
}


func TestJoinRetainsPermanentGroupCloseDiagnosticAfterRefundRetry(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(112); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !ctx.releaseBytes(1) {
		t.Fatal("failed to inject aggregate byte-accounting mismatch")
	}

	permanentErr := errors.New("completed Group child close diagnostic")
	source := &p101967HistoricalCloseIterator{closeErr: permanentErr}
	group := &localGroupStreamingIterator{
		inner: source,
		retainedReservation: reservation,
		resourceContext: ctx,
	}
	join := &streamJoinIterator{left: group}

	firstErr := join.Close()
	if !errors.Is(firstErr, permanentErr) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Join.Close=%v, want permanent child diagnostic and retryable refund failure", firstErr)
	}
	if join.left != group || group.retainedReservation != reservation {
		t.Fatal("first Close detached Group or lost its failed reservation owner")
	}
	if source.calls != 1 {
		t.Fatalf("source Close calls after first attempt=%d, want 1", source.calls)
	}

	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate byte balance: %v", err)
	}
	secondErr := join.Close()
	if !errors.Is(secondErr, permanentErr) {
		t.Fatalf("Join.Close after refund repair=%v, want permanent child diagnostic", secondErr)
	}
	if errors.Is(secondErr, ErrTableRetainedResourceCleanup) || strings.Contains(secondErr.Error(), "byte balance") {
		t.Fatalf("Join.Close after refund repair retained recovered reservation diagnostic: %v", secondErr)
	}
	if join.left != nil || group.retainedReservation != nil {
		t.Fatal("successful retry retained Group child or reservation")
	}
	if source.calls != 1 {
		t.Fatalf("source Close calls after retry=%d, want still 1", source.calls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup=%d, want 0", got)
	}
}

func TestRemoveTableIteratorRetryAttemptCausePreservesIndependentDiagnostic(t *testing.T) {
	retryErr := errors.New("retryable child close failure")
	permanentErr := errors.New("permanent child close diagnostic")
	probeErr := errors.New("transient cleanup-state probe panic")
	completed := fmt.Errorf("%w: retained cleanup wrapper: %w", ErrTableRetainedResourceCleanup, errors.Join(retryErr, permanentErr))
	priorAttempt := errors.Join(retryErr, probeErr)

	got := removeTableIteratorRetryAttemptCause(completed, priorAttempt)
	if !errors.Is(got, permanentErr) {
		t.Fatalf("filtered diagnostic=%v, want permanent child diagnostic", got)
	}
	if errors.Is(got, retryErr) || errors.Is(got, probeErr) {
		t.Fatalf("filtered diagnostic retained prior attempt: %v", got)
	}
	if got.Error() != permanentErr.Error() {
		t.Fatalf("filtered diagnostic=%q, want only %q", got, permanentErr)
	}
}


func TestRemoveTableIteratorRetryAttemptCauseDropsRetiredCleanupClassification(t *testing.T) {
	retryErr := errors.New("retryable retained reservation refund")
	probeErr := errors.New("transient cleanup-state probe panic")
	priorAttempt := errors.Join(retryErr, probeErr)

	t.Run("only retry attempt remains", func(t *testing.T) {
		completed := fmt.Errorf("%w: retained cleanup wrapper: %w", ErrTableRetainedResourceCleanup, retryErr)
		got := removeTableIteratorRetryAttemptCause(completed, priorAttempt)
		if got != nil {
			t.Fatalf("filtered diagnostic=%v, want nil after the only retry attempt was retired", got)
		}
	})

	t.Run("cleanup marker does not survive beside completed diagnostic", func(t *testing.T) {
		permanentErr := errors.New("completed child diagnostic")
		completed := fmt.Errorf("%w: retained cleanup wrapper: %w", ErrTableRetainedResourceCleanup, errors.Join(retryErr, permanentErr))
		got := removeTableIteratorRetryAttemptCause(completed, priorAttempt)
		if !errors.Is(got, permanentErr) {
			t.Fatalf("filtered diagnostic=%v, want completed child diagnostic", got)
		}
		if errors.Is(got, ErrTableRetainedResourceCleanup) || errors.Is(got, retryErr) || errors.Is(got, probeErr) {
			t.Fatalf("filtered diagnostic retained retired cleanup state: %v", got)
		}
		if got.Error() != permanentErr.Error() {
			t.Fatalf("filtered diagnostic=%q, want only %q", got, permanentErr)
		}
	})
}

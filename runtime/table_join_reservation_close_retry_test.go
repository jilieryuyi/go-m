package runtime

import (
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
type joinCloseErrorIterator struct {
	err error
	calls int
}
func (it *joinCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) { return Value{}, false, nil }
func (it *joinCloseErrorIterator) Close() error { it.calls++; return it.err }

func TestStreamJoinCleanupRetryPreservesUpstreamCloseError(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
	if !ctx.releaseBytes(64) { t.Fatal("failed to inject byte-accounting inconsistency") }
	sourceErr := errors.New("join source close failed")
	source := &joinCloseErrorIterator{err: sourceErr}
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

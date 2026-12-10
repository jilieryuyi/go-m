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

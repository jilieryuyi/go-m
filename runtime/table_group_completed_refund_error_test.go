package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGroupLocalCompletedGroupRefundFailureSurfacesOnNext(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	released, err := tableRetainedRowBytes(1)
	if err != nil {
		t.Fatalf("tableRetainedRowBytes: %v", err)
	}
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(released); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(released) {
		t.Fatal("failed to create aggregate/token mismatch")
	}

	source := &groupCloseCountingIterator{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		activeRows: []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext: context,
	}
	iterator.clearActiveGroup()
	if iterator.terminalReservationErr == nil || !errors.Is(iterator.terminalReservationErr, ErrTableRetainedResourceCleanup) || !strings.Contains(iterator.terminalReservationErr.Error(), "group completed reservation release") {
		t.Fatalf("terminal reservation error after completed-group cleanup = %v, want refund failure", iterator.terminalReservationErr)
	}
	if reservation.Bytes() != released {
		t.Fatalf("reservation bytes after failed refund = %d, want %d", reservation.Bytes(), released)
	}

	// The current output has already been published by the preceding Next.
	// The following Next must report the deferred cleanup error and close once.
	if _, ok, err := iterator.Next(context); ok || err == nil || !errors.Is(err, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(err.Error(), "group completed reservation release") {
		t.Fatalf("following Next=(ok=%t, err=%v), want deferred cleanup failure", ok, err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != released {
		t.Fatal("failed terminal cleanup discarded the live reservation")
	}

	// Repair the aggregate ledger and retry cleanup through Close.
	if err := context.consumeBytes(released); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	_ = iterator.Close() // The original close error remains cached for replay.
	if iterator.retainedReservation != nil {
		t.Fatal("successful cleanup retry did not clear the reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after retry = %d, want 0", got)
	}
}


// P10-1968: a terminal Group failure must win over an unrelated budget
// failure in a later caller context. The retained checkpoint is no longer
// eligible for handoff once terminalErr has been committed; cleanup must run
// against its existing owner instead.
func TestGroupLocalTerminalErrorPrecedesRetainedBudgetHandoff(t *testing.T) {
	oldContext := NewEvaluationContextWithLimits(nil, 10, 128)
	reservation := newRetainedByteReservation(oldContext)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	source := &groupCloseCountingIterator{}
	terminalErr := errors.New("group aggregation reached terminal failure")
	iterator := &localGroupStreamingIterator{
		inner: source,
		activeRows: []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext: oldContext,
		terminalErr: terminalErr,
	}
	undersized := NewEvaluationContextWithLimits(nil, 10, 1)

	if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, terminalErr) {
		t.Fatalf("Next=(ok=%t, err=%v), want original terminal error", ok, err)
	}
	if undersized.BytesConsumed() != 0 {
		t.Fatalf("undersized context charged %d bytes, want no handoff", undersized.BytesConsumed())
	}
	if oldContext.BytesConsumed() != 0 || reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatalf("terminal cleanup did not refund original owner: old=%d tokenBytes=%d tokenContext=%p",
			oldContext.BytesConsumed(), reservation.Bytes(), reservation.Context())
	}
	if source.closeCalls != 1 || !iterator.closed {
		t.Fatalf("terminal cleanup lifecycle: source closes=%d iterator closed=%t, want 1/true",
			source.closeCalls, iterator.closed)
	}
}


// P10-1969: cancellation is checked before retained-row ownership is moved.
// A canceled consumer must not become the budget owner for a checkpoint it
// cannot process, even when its budget would otherwise accept the transfer.
func TestGroupLocalCanceledContextDoesNotReceiveRetainedReservation(t *testing.T) {
	oldContext := NewEvaluationContextWithLimits(nil, 10, 128)
	reservation := newRetainedByteReservation(oldContext)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceledContext := NewEvaluationContextWithContext(host)
	source := &p8203GroupCloseSource{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		activeRows: []Value{NullValue()},
		retainedReservation: reservation,
		resourceContext: oldContext,
		active: true,
	}

	if _, ok, err := iterator.Next(canceledContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want context cancellation", ok, err)
	}
	if reservation.Context() != oldContext || reservation.Bytes() != 24 {
		t.Fatalf("reservation owner=%p bytes=%d, want original owner/24", reservation.Context(), reservation.Bytes())
	}
	if oldContext.BytesConsumed() != 24 || canceledContext.BytesConsumed() != 0 {
		t.Fatalf("balances after canceled Next: old=%d canceled=%d, want 24/0",
			oldContext.BytesConsumed(), canceledContext.BytesConsumed())
	}
	if source.nextCalls != 0 || source.closeCalls != 0 {
		t.Fatalf("source calls after canceled Next: Next=%d Close=%d, want 0/0", source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if oldContext.BytesConsumed() != 0 || reservation.Context() != nil {
		t.Fatalf("Close did not release original owner: bytes=%d tokenContext=%p", oldContext.BytesConsumed(), reservation.Context())
	}
}

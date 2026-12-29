package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p1979EOFProbeCloseIterator struct {
	nextCalls    int
	closeCalls   int
	pending      bool
	closeFailure error
	failures     int
}

func (it *p1979EOFProbeCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *p1979EOFProbeCloseIterator) Close() error {
	it.closeCalls++
	if it.failures > 0 {
		it.failures--
		return it.closeFailure
	}
	it.pending = false
	return nil
}

func (it *p1979EOFProbeCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-1979 guards the EOF handoff: a probe iterator whose Close still owns
// resources must remain attached to Join so an explicit outer Close can retry.
func TestStreamJoinRetainsProbeOwnerWhenEOFCloseRemainsPending(t *testing.T) {
	closeFailure := errors.New("P10-1979 probe EOF cleanup remains pending")
	probe := &p1979EOFProbeCloseIterator{
		pending:      true,
		closeFailure: closeFailure,
		failures:     2,
	}
	iterator := &streamJoinIterator{
		left:        probe,
		initialized: true,
		kind:        JoinKindInner,
	}

	state, ok := TableRowIterator(iterator).(tableIteratorCleanupState)
	if !ok || !state.tableIteratorCleanupPending() {
		t.Fatal("Join should report the attached probe owner before EOF")
	}

	_, hasRow, nextErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(nextErr, closeFailure) {
		t.Fatalf("EOF Next=(%t,%v), want probe cleanup failure", hasRow, nextErr)
	}
	// Each demand owns one Close attempt. A second Next retries the retained
	// child after durable EOF without polling its source again.
	_, hasRow, retryErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("EOF cleanup retry=(%t,%v), want second probe cleanup failure", hasRow, retryErr)
	}
	if probe.nextCalls != 1 {
		t.Fatalf("probe Next calls=%d, want exactly one EOF observation", probe.nextCalls)
	}
	if probe.closeCalls != 2 {
		t.Fatalf("probe Close calls after EOF/deferred cleanup=%d, want 2", probe.closeCalls)
	}
	if iterator.left != probe || !probe.pending || !state.tableIteratorCleanupPending() {
		t.Fatal("Join discarded the probe owner while its cleanup remained pending")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit Close retry=%v, want successful cleanup with transient diagnostic cleared", err)
	}
	if probe.closeCalls != 3 || probe.pending {
		t.Fatalf("probe Close calls=%d pending=%t, want 3/false", probe.closeCalls, probe.pending)
	}
	if iterator.left != nil || state.tableIteratorCleanupPending() {
		t.Fatal("Join retained probe ownership after cleanup completed")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close=%v, want nil after cleanup completed", err)
	}
	if probe.closeCalls != 3 {
		t.Fatalf("repeated Close replayed probe callback: calls=%d, want 3", probe.closeCalls)
	}
}

type p24505EOFProbeDiagnosticRetryIterator struct {
	closeCalls int
	pending    bool
	firstErr   error
	retryErr   error
}

func (it *p24505EOFProbeDiagnosticRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p24505EOFProbeDiagnosticRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	it.pending = false
	return it.retryErr
}

func (it *p24505EOFProbeDiagnosticRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

// A retry that completes the EOF probe cleanup may still report a diagnostic.
// Join must detach the completed child and replace the transient pending error
// with the completed diagnostic for subsequent Close calls.
func TestStreamJoinCachesCompletedProbeRetryDiagnostic(t *testing.T) {
	firstFailure := errors.New("Join EOF probe cleanup remains pending")
	retryDiagnostic := errors.New("Join EOF probe cleanup completed with diagnostic")
	probe := &p24505EOFProbeDiagnosticRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &streamJoinIterator{
		left:        probe,
		initialized: true,
		kind:        JoinKindInner,
	}

	if err := iterator.Close(); !errors.Is(err, firstFailure) {
		t.Fatalf("first Close() = %v, want pending probe cleanup failure", err)
	}
	if iterator.left != probe || !probe.pending || probe.closeCalls != 1 {
		t.Fatalf("first cleanup state: owner=%p pending=%t calls=%d",
			iterator.left, probe.pending, probe.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed probe diagnostic", err)
	}
	if errors.Is(iterator.closedResultErr, firstFailure) ||
		iterator.left != nil || probe.pending || probe.closeCalls != 2 {
		t.Fatalf("retry cleanup state: cached=%v owner=%p pending=%t calls=%d",
			iterator.closedResultErr, iterator.left, probe.pending, probe.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("terminal Close() = %v, want cached completed diagnostic", err)
	}
	if probe.closeCalls != 2 {
		t.Fatalf("terminal Close() replayed probe cleanup: calls=%d, want 2", probe.closeCalls)
	}
}

// Join owns both its EOF probe and provisional output budget until each
// cleanup succeeds. A later child retry diagnostic must survive successful
// reservation recovery without retaining the transient refund failure.
func TestStreamJoinCachesProbeRetryDiagnosticAcrossOutputReservationRecovery(t *testing.T) {
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(16); err != nil {
		t.Fatalf("reserve pending output: %v", err)
	}
	if !ctx.releaseBytes(16) {
		t.Fatal("failed to prepare output reservation refund fault")
	}

	firstFailure := errors.New("Join probe cleanup pending during output refund failure")
	retryDiagnostic := errors.New("Join probe cleanup completed with retry diagnostic")
	probe := &p24505EOFProbeDiagnosticRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &streamJoinIterator{
		left:              probe,
		initialized:       true,
		kind:              JoinKindInner,
		outputReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, firstFailure) ||
		!strings.Contains(firstErr.Error(), "join pending output reservation release") {
		t.Fatalf("first Close() = %v, want probe and output-refund failures", firstErr)
	}
	if iterator.left != probe || iterator.outputReservation != reservation ||
		!probe.pending || probe.closeCalls != 1 {
		t.Fatalf("first cleanup state: child=%p pending=%t calls=%d reservation=%p",
			iterator.left, probe.pending, probe.closeCalls, iterator.outputReservation)
	}

	if err := ctx.consumeBytes(16); err != nil {
		t.Fatalf("restore output accounting: %v", err)
	}
	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed probe diagnostic", secondErr)
	}
	if errors.Is(secondErr, firstFailure) ||
		strings.Contains(secondErr.Error(), "join pending output reservation release") {
		t.Fatalf("retry Close() retained transient failures: %v", secondErr)
	}
	if iterator.left != nil || iterator.outputReservation != nil ||
		probe.pending || probe.closeCalls != 2 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup: child=%p pending=%t calls=%d reservation=%p consumed=%d",
			iterator.left, probe.pending, probe.closeCalls, iterator.outputReservation, ctx.BytesConsumed())
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("terminal Close() = %v, want cached completed probe diagnostic", err)
	}
	if probe.closeCalls != 2 {
		t.Fatalf("terminal Close() replayed probe cleanup: calls=%d, want 2", probe.closeCalls)
	}
}

package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLocalGroupStreamingCloseRetriesActiveGroupRefund(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	reservation := newRetainedByteReservation(ctx)
	const retainedBytes int64 = 40 // one row slot plus retained key-vector estimate
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}

	inner := &matchingRowsTestIterator{}
	iterator := &localGroupStreamingIterator{
		inner: inner,
		retainedReservation: reservation,
		resourceContext: ctx,
		active: true,
		activeRows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 16,
	}

	iterator.clearActiveGroup()
	if iterator.terminalErr != nil {
		t.Fatalf("retryable reservation failure polluted terminal operation error: %v", iterator.terminalErr)
	}
	if iterator.terminalReservationErr == nil || !errors.Is(iterator.terminalReservationErr, ErrTableRetainedResourceCleanup) || !strings.Contains(iterator.terminalReservationErr.Error(), "evaluation context byte balance") {
		t.Fatalf("terminal reservation cleanup error = %v, want retained reservation refund failure", iterator.terminalReservationErr)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != retainedBytes {
		t.Fatal("failed active-group refund lost the reservation owner or its balance")
	}
	if len(iterator.activeRows) != 0 || iterator.activeKeyBytes != 0 {
		t.Fatal("completed group references were not cleared after the result boundary")
	}

	if err := iterator.Close(); err == nil || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Close while refund is still pending: %v, want retained-resource cleanup error", err)
	}
	if iterator.retainedReservation != reservation {
		t.Fatal("failed Close retry lost the retained reservation owner")
	}
	if iterator.reservationRecoveryDiagnosticRequired || iterator.reservationSourceCloseHistoryRequired {
		t.Fatalf("Next-published completed-group refund was misclassified as source-coupled history: recovery=%t source=%t",
			iterator.reservationRecoveryDiagnosticRequired, iterator.reservationSourceCloseHistoryRequired)
	}
	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	if got := ctx.BytesConsumed(); got != retainedBytes {
		t.Fatalf("repaired context balance=%d, want %d before retry", got, retainedBytes)
	}
	var releaseObservations []retainedByteReservationReleaseObservation
	restoreObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		releaseObservations = append(releaseObservations, observation)
	})
	retryErr := iterator.Close()
	restoreObserver()
	if retryErr != nil {
		var diagnostics strings.Builder
		for _, observation := range releaseObservations {
			fmt.Fprintf(&diagnostics, " [token=%p owner=%p bytes=%d before=%d after=%d err=%v]",
				observation.reservation, observation.context, observation.bytes,
				observation.before, observation.after, observation.err)
		}
		t.Fatalf("Close after repair: %v; ctx=%p balance=%d token=%p owner=%p bytes=%d observations:%s",
			retryErr, ctx, ctx.BytesConsumed(), reservation, reservation.Context(), reservation.Bytes(), diagnostics.String())
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("Close did not release the retained group reservation")
	}
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("parent recovery diagnostic=%v, want retained refund history", recovered)
	}
	if iterator.terminalReservationErr != nil {
		t.Fatalf("successful refund retained pending reservation diagnostic: %v", iterator.terminalReservationErr)
	}
	if iterator.reservationGroupCompletionHistoryRequired {
		t.Fatal("recovered active-group reservation still requires a pending-refund diagnostic")
	}
	if _, ok, err := iterator.Next(ctx); ok || errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next after repaired refund = (ok=%v, err=%v), want no stale reservation cleanup error; reservation=%p tokenContext=%p tokenBytes=%d ctxBytes=%d terminalReservationErr=%v fromGroup=%t fromFinalGroup=%t releaseErr=%v releaseHistory=%v groupHistoryRequired=%t recoveryRequired=%t sourceHistoryRequired=%t releaseEverFailed=%t closedResultErr=%v innerAttached=%t pendingChildErr=%v closeErr=%v", ok, err, iterator.retainedReservation, reservation.Context(), reservation.Bytes(), ctx.BytesConsumed(), iterator.terminalReservationErr, iterator.terminalReservationErrFromGroupCompletion, iterator.terminalReservationErrFromFinalGroupCompletion, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr, iterator.reservationGroupCompletionHistoryRequired, iterator.reservationRecoveryDiagnosticRequired, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseEverFailed, iterator.closedResultErr, iterator.inner != nil, iterator.pendingChildErr, iterator.closeErr)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context bytes after cleanup retry = %d, want 0", got)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly one", inner.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls after repeated Close = %d, want one", inner.closeCalls)
	}
}


func TestLocalGroupCloseRecoveryPreservesParentRefundHistoryAfterGroupFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	reservation := newRetainedByteReservation(ctx)
	const retainedBytes int64 = 40 // one row slot plus retained key-vector estimate
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}

	iterator := &localGroupStreamingIterator{
		resourceContext: ctx,
		retainedReservation: reservation,
		active: true,
		activeRows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
		activeKeyBytes: 16,
	}
	iterator.clearActiveGroup()
	if iterator.terminalReservationErr == nil || !iterator.terminalReservationErrFromGroupCompletion {
		t.Fatalf("completed-group refund state: err=%v provenance=%t, want published retryable refund failure",
			iterator.terminalReservationErr, iterator.terminalReservationErrFromGroupCompletion)
	}

	// Repair the accounting before Close gets its first retry. This exercises
	// recovery of a failure first published by clearActiveGroup, without an
	// intervening failed Close setting the parent-history bookkeeping.
	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after repaired group refund: %v, want successful cleanup", err)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatal("successful Close did not release the recovered group reservation")
	}
	if iterator.terminalReservationErr != nil || iterator.terminalReservationErrFromGroupCompletion {
		t.Fatalf("successful Close retained pending group refund: err=%v provenance=%t",
			iterator.terminalReservationErr, iterator.terminalReservationErrFromGroupCompletion)
	}
	if !iterator.reservationReleaseEverFailed {
		t.Fatal("recovered group refund was not recorded for parent reservation diagnostics")
	}
	if iterator.reservationRecoveryDiagnosticRequired || iterator.reservationSourceCloseHistoryRequired {
		t.Fatalf("completed-group refund armed direct/source recovery: recovery=%t source=%t",
			iterator.reservationRecoveryDiagnosticRequired, iterator.reservationSourceCloseHistoryRequired)
	}
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("parent reservation recovery diagnostic=%v, want retained refund history", recovered)
	}
	if recovered := iterator.tableIteratorRecoveredCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("generic parent recovery diagnostic=%v, want retained refund history", recovered)
	}
	if iterator.reservationGroupCompletionHistoryRequired {
		t.Fatal("recovered completed-group reservation still requires a pending-refund diagnostic")
	}
	if _, ok, err := iterator.Next(ctx); ok || errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next after repaired group refund=(ok=%t, err=%v), want clean EOF; reservation=%p tokenContext=%p tokenBytes=%d ctxBytes=%d terminalReservationErr=%v fromGroup=%t fromFinalGroup=%t releaseErr=%v releaseHistory=%v groupHistoryRequired=%t recoveryRequired=%t sourceHistoryRequired=%t releaseEverFailed=%t closedResultErr=%v innerAttached=%t pendingChildErr=%v closeErr=%v", ok, err, iterator.retainedReservation, reservation.Context(), reservation.Bytes(), ctx.BytesConsumed(), iterator.terminalReservationErr, iterator.terminalReservationErrFromGroupCompletion, iterator.terminalReservationErrFromFinalGroupCompletion, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr, iterator.reservationGroupCompletionHistoryRequired, iterator.reservationRecoveryDiagnosticRequired, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseEverFailed, iterator.closedResultErr, iterator.inner != nil, iterator.pendingChildErr, iterator.closeErr)
	}
}

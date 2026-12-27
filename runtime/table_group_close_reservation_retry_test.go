package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

type groupCloseCountingIterator struct {
	closeCalls int
}

func (it *groupCloseCountingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCloseCountingIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *groupCloseCountingIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalCloseRetainsReservationAfterRefundFailure(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	// No source or Equality owner participates in this direct reservation
	// cleanup. Its recovered refund remains stable direct-Close history.
	iterator := &localGroupStreamingIterator{
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close error = %v, want retained reservation refund error", firstErr)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 64 {
		t.Fatal("first Close discarded the live retained reservation")
	}
	if !iterator.reservationDirectCloseHistoryRequired || iterator.reservationReleaseHistoryErr == nil {
		t.Fatalf("first direct Close did not retain its provenance/history: directRequired=%t history=%v terminalReservationErr=%v closeCallFromNext=%t closeAttemptedFromNext=%t",
			iterator.reservationDirectCloseHistoryRequired, iterator.reservationReleaseHistoryErr,
			iterator.terminalReservationErr, iterator.closeCallFromNext, iterator.closeAttemptedFromNext)
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := iterator.Close(); err == nil || !strings.Contains(err.Error(), "group retained reservation release") {
		t.Fatalf("second Close error = %v, want stable cached cleanup error", err)
	}
	if iterator.retainedReservation != nil {
		t.Fatal("successful retry did not clear the released reservation")
	}
	if !iterator.reservationDirectCloseHistoryRequired {
		t.Fatal("recovered direct-Close refund lost its stable diagnostic requirement")
	}
	thirdErr := iterator.Close()
	if thirdErr == nil || !strings.Contains(thirdErr.Error(), "group retained reservation release") {
		t.Fatalf("third Close error = %v, want stable historical refund diagnostic", thirdErr)
	}
	if iterator.retainedReservation != nil || context.BytesConsumed() != 0 {
		t.Fatalf("third Close retained reservation or ledger bytes: reservation=%p consumed=%d",
			iterator.retainedReservation, context.BytesConsumed())
	}
}

// groupCloseCompletedDiagnosticIterator models a child whose Close returns
// a diagnostic even though its own cleanup has completed.
type groupCloseCompletedDiagnosticIterator struct {
	closeCalls int
}

func (it *groupCloseCompletedDiagnosticIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCloseCompletedDiagnosticIterator) Close() error {
	it.closeCalls++
	return errors.New("historical child close diagnostic")
}

func (it *groupCloseCompletedDiagnosticIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestGroupCloseDoesNotReplayCompletedChildAfterReservationRetry(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	child := &groupCloseCompletedDiagnosticIterator{}
	iterator := &localGroupStreamingIterator{
		inner: child,
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if firstErr == nil || !strings.Contains(firstErr.Error(), "historical child close diagnostic") {
		t.Fatalf("first Close error=%v, want child diagnostic", firstErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls after first attempt=%d, want 1", child.closeCalls)
	}
	if iterator.inner != nil {
		t.Fatal("completed child cleanup handle was retained")
	}
	if iterator.retainedReservation != reservation {
		t.Fatal("failed reservation refund lost its owner")
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "historical child close diagnostic") {
		t.Fatalf("retry Close error=%v, want persistent child diagnostic", secondErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls after reservation retry=%d, want still 1", child.closeCalls)
	}
	if iterator.retainedReservation != nil || context.BytesConsumed() != 0 {
		t.Fatalf("reservation after retry=%p context bytes=%d, want nil/0",
			iterator.retainedReservation, context.BytesConsumed())
	}
}


// groupCloseRetryingIterator reports one retryable child cleanup failure.
type groupCloseRetryingIterator struct {
	closeCalls int
	pending bool
	failure error
}

func (it *groupCloseRetryingIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCloseRetryingIterator) Close() error {
	it.closeCalls++
	if it.pending {
		it.pending = false
		return nil
	}
	it.pending = true
	return it.failure
}

func (it *groupCloseRetryingIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestGroupCloseRetriesChildAndReservationIndependently(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}

	childFailure := errors.New("retryable group child close failure")
	child := &groupCloseRetryingIterator{failure: childFailure}
	iterator := &localGroupStreamingIterator{
		inner: child,
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childFailure) ||
		!strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close=%v, want child and reservation failures", firstErr)
	}
	if !child.pending || child.closeCalls != 1 || iterator.inner != child {
		t.Fatalf("first child state: pending=%t calls=%d retained=%t, want pending/1/true",
			child.pending, child.closeCalls, iterator.inner == child)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 64 {
		t.Fatal("first Close lost the outstanding reservation")
	}

	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "group retained reservation release") {
		t.Fatalf("second Close=%v, want reservation refund failure", secondErr)
	}
	if errors.Is(secondErr, childFailure) || iterator.pendingChildErr != nil {
		t.Fatalf("second Close retained completed child failure: err=%v pending=%v", secondErr, iterator.pendingChildErr)
	}
	if child.pending || child.closeCalls != 2 || iterator.inner != nil {
		t.Fatalf("second child state: pending=%t calls=%d retained=%t, want complete/2/false",
			child.pending, child.closeCalls, iterator.inner == child)
	}
	if !errors.Is(firstErr, childFailure) {
		t.Fatal("first attempt did not preserve the child cleanup diagnostic")
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 64 {
		t.Fatal("second Close lost the outstanding reservation")
	}

	// Repair only the aggregate byte counter. The third Close must retry the
	// reservation refund without replaying the already completed child Close.
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after restoring accounting: %v", err)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || context.BytesConsumed() != 0 {
		t.Fatalf("reservation after final retry: owner=%p bytes=%d context=%p consumed=%d",
			iterator.retainedReservation, reservation.Bytes(), reservation.Context(), context.BytesConsumed())
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls after reservation retry=%d, want 2", child.closeCalls)
	}
}


func TestGroupCloseKeepsChildRetryIndependentAfterReservationRelease(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}

	childFailure := errors.New("retryable child close after reservation release")
	child := &groupCloseRetryingIterator{failure: childFailure}
	iterator := &localGroupStreamingIterator{
		inner: child,
		retainedReservation: reservation,
		resourceContext: context,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childFailure) {
		t.Fatalf("first Close=%v, want child cleanup failure", firstErr)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || context.BytesConsumed() != 0 {
		t.Fatalf("reservation after first Close: owner=%p bytes=%d context=%p consumed=%d, want fully released",
			iterator.retainedReservation, reservation.Bytes(), reservation.Context(), context.BytesConsumed())
	}
	if !child.pending || child.closeCalls != 1 || iterator.inner != child {
		t.Fatalf("child after first Close: pending=%t calls=%d retained=%t, want pending/1/true",
			child.pending, child.closeCalls, iterator.inner == child)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close after child recovery: %v", err)
	}
	if child.pending || child.closeCalls != 2 || iterator.inner != nil {
		t.Fatalf("child after retry: pending=%t calls=%d retained=%t, want complete/2/false",
			child.pending, child.closeCalls, iterator.inner == child)
	}
	if iterator.retainedReservation != nil || context.BytesConsumed() != 0 {
		t.Fatalf("retry changed released reservation: owner=%p consumed=%d, want nil/0",
			iterator.retainedReservation, context.BytesConsumed())
	}
}


func TestGroupCloseRetriesNestedEqualityAndSourceCleanupTogether(t *testing.T) {
	ctx := NewEvaluationContext()
	const groupRetained = int64(64)
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(groupRetained); err != nil {
		t.Fatalf("reserve group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}

	equalityFailure := errors.New("nested equality cursor cleanup failed")
	sourceFailure := errors.New("group source cleanup failed")
	equalityChild := &retryableEqualityCloseIterator{closeErr: equalityFailure}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, equalityFailure) || !errors.Is(firstErr, sourceFailure) {
		t.Fatalf("first Close=%v, want nested equality and source failures", firstErr)
	}
	if iterator.candidateEquality == nil || iterator.inner != sourceChild ||
		!equalityChild.pending || equalityChild.calls != 1 ||
		!sourceChild.pending || sourceChild.closeCalls != 1 {
		t.Fatalf("first cleanup ownership: equality=%p child=(%d,%t) source=(%d,%t)",
			iterator.candidateEquality, equalityChild.calls, equalityChild.pending,
			sourceChild.closeCalls, sourceChild.pending)
	}
	if iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		iterator.candidateEquality.pendingReservation != equalityReservation ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("first reservation ownership: group=%p/%d equality=%p/%d",
			iterator.retainedReservation, groupReservation.Bytes(),
			iterator.candidateEquality.pendingReservation, equalityReservation.Bytes())
	}
	if got := ctx.BytesConsumed(); got != valueEqualityPairRetainedBytes {
		t.Fatalf("bytes after first Close=%d, want nested equality reservation %d",
			got, valueEqualityPairRetainedBytes)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close=%v, want both cleanup chains recovered", err)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil ||
		equalityChild.pending || equalityChild.calls != 2 ||
		sourceChild.pending || sourceChild.closeCalls != 2 {
		t.Fatalf("recovered cleanup ownership: equality=%p child=(%d,%t) source=(%d,%t)",
			iterator.candidateEquality, equalityChild.calls, equalityChild.pending,
			sourceChild.closeCalls, sourceChild.pending)
	}
	if iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservations: group=%p/%d equality=%d context=%p consumed=%d",
			iterator.retainedReservation, groupReservation.Bytes(),
			equalityReservation.Bytes(), equalityReservation.Context(), ctx.BytesConsumed())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close=%v, want idempotent success", err)
	}
	if equalityChild.calls != 2 || sourceChild.closeCalls != 2 {
		t.Fatalf("third Close replayed cleanup: equality=%d source=%d",
			equalityChild.calls, sourceChild.closeCalls)
	}
}


func TestGroupCloseCachesCompletedNestedEqualityDiagnosticWhileSourceRetries(t *testing.T) {
	ctx := NewEvaluationContext()
	const groupRetained = int64(64)
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(groupRetained); err != nil {
		t.Fatalf("reserve group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve equality frame: %v", err)
	}

	equalityFailure := errors.New("completed nested equality cleanup diagnostic")
	sourceFailure := errors.New("pending Group source cleanup")
	equalityChild := &completedDiagnosticEqualityCloseIterator{closeErr: equalityFailure}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, equalityFailure) || !errors.Is(firstErr, sourceFailure) {
		t.Fatalf("first Close=%v, want completed equality diagnostic and source retry error", firstErr)
	}
	if equalityChild.calls != 1 || iterator.candidateEquality != nil ||
		!sourceChild.pending || sourceChild.closeCalls != 1 {
		t.Fatalf("first cleanup state: equality calls=%d owner=%p source=(%d,%t)",
			equalityChild.calls, iterator.candidateEquality, sourceChild.closeCalls, sourceChild.pending)
	}
	if groupReservation.Bytes() != 0 || equalityReservation.Bytes() != 0 ||
		equalityReservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("first Close retained bytes: group=%d equality=%d consumed=%d",
			groupReservation.Bytes(), equalityReservation.Bytes(), ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, equalityFailure) || errors.Is(secondErr, sourceFailure) {
		t.Fatalf("second Close=%v, want only the historical equality diagnostic", secondErr)
	}
	if equalityChild.calls != 1 || sourceChild.closeCalls != 2 || sourceChild.pending {
		t.Fatalf("second cleanup replayed completed equality or failed source retry: equality=%d source=(%d,%t)",
			equalityChild.calls, sourceChild.closeCalls, sourceChild.pending)
	}
	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, equalityFailure) || errors.Is(thirdErr, sourceFailure) {
		t.Fatalf("third Close=%v, want stable historical equality diagnostic", thirdErr)
	}
	if equalityChild.calls != 1 || sourceChild.closeCalls != 2 {
		t.Fatalf("terminal Close replayed cleanup: equality=%d source=%d",
			equalityChild.calls, sourceChild.closeCalls)
	}
}

func TestGroupCloseCachesChildRetryDiagnosticAcrossReservationRecovery(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}

	firstFailure := errors.New("child cleanup pending during reservation refund failure")
	retryDiagnostic := errors.New("child cleanup completed with retry diagnostic")
	child := &groupLocalDiagnosticOnRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &localGroupStreamingIterator{
		inner:               child,
		retainedReservation: reservation,
		resourceContext:     context,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, firstFailure) ||
		!strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close() = %v, want child and reservation failures", firstErr)
	}
	if iterator.inner != child || iterator.retainedReservation != reservation ||
		!child.pending || child.closeCalls != 1 {
		t.Fatalf("first cleanup ownership: child=%p pending=%t calls=%d reservation=%p",
			iterator.inner, child.pending, child.closeCalls, iterator.retainedReservation)
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	secondErr := iterator.Close()
	if !errors.Is(secondErr, retryDiagnostic) {
		t.Fatalf("second Close() = %v, want completed child retry diagnostic", secondErr)
	}
	if !errors.Is(secondErr, firstFailure) ||
		strings.Contains(secondErr.Error(), "group retained reservation release") {
		t.Fatalf("second Close() lost completed child history or retained reservation failure: %v", secondErr)
	}
	if iterator.inner != nil || iterator.retainedReservation != nil ||
		child.pending || child.closeCalls != 2 || context.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup: child owner=%p pending=%t calls=%d reservation=%p consumed=%d",
			iterator.inner, child.pending, child.closeCalls, iterator.retainedReservation, context.BytesConsumed())
	}

	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, retryDiagnostic) {
		t.Fatalf("third Close() = %v, want cached completed child diagnostic", thirdErr)
	}
	if child.closeCalls != 2 {
		t.Fatalf("terminal Close() replayed child cleanup: calls=%d, want 2", child.closeCalls)
	}
}


type groupCleanupStatePanicOnceIterator struct {
	closeCalls int
	probeCalls int
	firstErr   error
	retryErr   error
}

func (it *groupCleanupStatePanicOnceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCleanupStatePanicOnceIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	return it.retryErr
}

func (it *groupCleanupStatePanicOnceIterator) tableIteratorCleanupPending() bool {
	it.probeCalls++
	if it.probeCalls == 1 {
		panic("nested equality cleanup state unavailable")
	}
	return false
}

// Group must keep ownership of a nested equality cursor when its cleanup-state
// probe panics, while independently releasing its own retained reservation and
// retrying its source. A later Close recovers the nested chain exactly once.
func TestGroupCloseRetainsNestedEqualityAfterCleanupStateProbePanic(t *testing.T) {
	ctx := NewEvaluationContext()
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested equality frame: %v", err)
	}

	equalityFailure := errors.New("nested equality cleanup pending after probe panic")
	equalityDiagnostic := errors.New("nested equality cleanup completed with diagnostic")
	sourceFailure := errors.New("Group source cleanup pending")
	equalityChild := &groupCleanupStatePanicOnceIterator{
		firstErr: equalityFailure,
		retryErr: equalityDiagnostic,
	}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	for _, want := range []error{equalityFailure, sourceFailure} {
		if !errors.Is(firstErr, want) {
			t.Fatalf("first Close() = %v, want %v", firstErr, want)
		}
	}
	if !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("first Close() = %v, want nested cleanup-state panic diagnostic", firstErr)
	}
	if iterator.candidateEquality == nil || iterator.inner != sourceChild ||
		equalityChild.closeCalls != 1 || equalityChild.probeCalls != 1 ||
		sourceChild.closeCalls != 1 || !sourceChild.pending {
		t.Fatalf("first cleanup ownership: equality=%p child=(%d/%d) source=(%d,%t)",
			iterator.candidateEquality, equalityChild.closeCalls, equalityChild.probeCalls,
			sourceChild.closeCalls, sourceChild.pending)
	}
	if iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		iterator.candidateEquality.pendingReservation != equalityReservation ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes ||
		ctx.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("first reservation ownership: group=%p/%d equality=%p/%d consumed=%d",
			iterator.retainedReservation, groupReservation.Bytes(),
			iterator.candidateEquality.pendingReservation, equalityReservation.Bytes(),
			ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, equalityDiagnostic) {
		t.Fatalf("second Close() = %v, want completed nested equality diagnostic", secondErr)
	}
	if errors.Is(secondErr, equalityFailure) || errors.Is(secondErr, sourceFailure) ||
		strings.Contains(secondErr.Error(), "cleanup-state query panicked") {
		t.Fatalf("second Close() retained transient cleanup failures: %v", secondErr)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil ||
		equalityChild.closeCalls != 2 || equalityChild.probeCalls != 2 ||
		sourceChild.closeCalls != 2 || sourceChild.pending {
		t.Fatalf("recovered cleanup ownership: equality=%p child=(%d/%d) source=(%d,%t)",
			iterator.candidateEquality, equalityChild.closeCalls, equalityChild.probeCalls,
			sourceChild.closeCalls, sourceChild.pending)
	}
	if iterator.retainedReservation != nil || iterator.resourceContext != nil ||
		equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservations: group=%p equality=%d context=%p consumed=%d",
			iterator.retainedReservation, equalityReservation.Bytes(),
			equalityReservation.Context(), ctx.BytesConsumed())
	}

	thirdErr := iterator.Close()
	if !errors.Is(thirdErr, equalityDiagnostic) ||
		equalityChild.closeCalls != 2 || equalityChild.probeCalls != 2 ||
		sourceChild.closeCalls != 2 {
		t.Fatalf("terminal Close() = %v, child=(%d/%d) source=%d; want cached diagnostic without replay",
			thirdErr, equalityChild.closeCalls, equalityChild.probeCalls, sourceChild.closeCalls)
	}
}


type groupClosePanicOnceIterator struct {
	closeCalls int
}

func (it *groupClosePanicOnceIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupClosePanicOnceIterator) Close() error {
	it.closeCalls++
	panic("nested equality cursor Close exploded")
}

func TestGroupCloseCachesNestedEqualityClosePanicWhileSourceRetries(t *testing.T) {
	ctx := NewEvaluationContext()
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	sourceFailure := errors.New("Group source remains pending after nested Close panic")
	equalityChild := &groupClosePanicOnceIterator{}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	if firstErr == nil ||
		!strings.Contains(firstErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		!errors.Is(firstErr, sourceFailure) {
		t.Fatalf("first Close() = %v, want cached nested Close panic and retryable source error", firstErr)
	}
	if iterator.candidateEquality != nil || equalityChild.closeCalls != 1 ||
		!sourceChild.pending || sourceChild.closeCalls != 1 {
		t.Fatalf("first cleanup state: equality=%p calls=%d source=(%d,%t)",
			iterator.candidateEquality, equalityChild.closeCalls,
			sourceChild.closeCalls, sourceChild.pending)
	}
	if iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		ctx.BytesConsumed() != 0 {
		t.Fatalf("first reservation cleanup: group=%p/%d equality=%d context=%p consumed=%d",
			iterator.retainedReservation, groupReservation.Bytes(),
			equalityReservation.Bytes(), equalityReservation.Context(), ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if secondErr == nil ||
		!strings.Contains(secondErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		errors.Is(secondErr, sourceFailure) {
		t.Fatalf("second Close() = %v, want only cached nested panic diagnostic", secondErr)
	}
	if equalityChild.closeCalls != 1 || sourceChild.closeCalls != 2 || sourceChild.pending ||
		iterator.candidateEquality != nil || iterator.inner != nil {
		t.Fatalf("retry cleanup replayed panic or failed source retry: equality=%d source=(%d,%t)",
			equalityChild.closeCalls, sourceChild.closeCalls, sourceChild.pending)
	}

	thirdErr := iterator.Close()
	if thirdErr == nil ||
		!strings.Contains(thirdErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		equalityChild.closeCalls != 1 || sourceChild.closeCalls != 2 {
		t.Fatalf("terminal Close() = %v, calls equality=%d source=%d; want stable diagnostic without replay",
			thirdErr, equalityChild.closeCalls, sourceChild.closeCalls)
	}
}


func TestGroupClosePreservesNestedPanicWhileSiblingCursorRetries(t *testing.T) {
	ctx := NewEvaluationContext()
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	rightFailure := errors.New("nested Equality right cursor cleanup pending")
	sourceFailure := errors.New("Group source cleanup pending beside nested cursor retry")
	leftChild := &groupClosePanicOnceIterator{}
	rightChild := &groupCloseRetryingIterator{failure: rightFailure}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{
				leftTableIterator: leftChild,
				rightTableIterator: rightChild,
			}},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	for _, want := range []error{
		rightFailure,
		sourceFailure,
	} {
		if !errors.Is(firstErr, want) {
			t.Fatalf("first Close() = %v, want %v", firstErr, want)
		}
	}
	if !strings.Contains(firstErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") {
		t.Fatalf("first Close() = %v, want completed left-cursor panic diagnostic", firstErr)
	}
	if leftChild.closeCalls != 1 || rightChild.closeCalls != 1 || !rightChild.pending ||
		sourceChild.closeCalls != 1 || !sourceChild.pending || iterator.candidateEquality == nil {
		t.Fatalf("first cleanup ownership: left=%d right=(%d,%t) source=(%d,%t) equality=%p",
			leftChild.closeCalls, rightChild.closeCalls, rightChild.pending,
			sourceChild.closeCalls, sourceChild.pending, iterator.candidateEquality)
	}
	if iterator.candidateEquality.pendingReservation != equalityReservation ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes ||
		iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		ctx.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("first reservations: equality=%p/%d group=%p/%d consumed=%d",
			iterator.candidateEquality.pendingReservation, equalityReservation.Bytes(),
			iterator.retainedReservation, groupReservation.Bytes(), ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if secondErr == nil ||
		!strings.Contains(secondErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		errors.Is(secondErr, rightFailure) || errors.Is(secondErr, sourceFailure) {
		t.Fatalf("second Close() = %v, want only preserved completed panic diagnostic", secondErr)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil ||
		leftChild.closeCalls != 1 || rightChild.closeCalls != 2 || rightChild.pending ||
		sourceChild.closeCalls != 2 || sourceChild.pending {
		t.Fatalf("retry cleanup: equality=%p inner=%p left=%d right=(%d,%t) source=(%d,%t)",
			iterator.candidateEquality, iterator.inner, leftChild.closeCalls,
			rightChild.closeCalls, rightChild.pending, sourceChild.closeCalls, sourceChild.pending)
	}
	if equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		groupReservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservations: equality=%d context=%p group=%d consumed=%d",
			equalityReservation.Bytes(), equalityReservation.Context(),
			groupReservation.Bytes(), ctx.BytesConsumed())
	}

	thirdErr := iterator.Close()
	if thirdErr == nil ||
		!strings.Contains(thirdErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		leftChild.closeCalls != 1 || rightChild.closeCalls != 2 || sourceChild.closeCalls != 2 {
		t.Fatalf("terminal Close() = %v, calls left=%d right=%d source=%d; want cached diagnostic without replay",
			thirdErr, leftChild.closeCalls, rightChild.closeCalls, sourceChild.closeCalls)
	}
}


func TestGroupClosePreservesPanicAcrossEqualityFrames(t *testing.T) {
	ctx := NewEvaluationContext()
	groupReservation := newRetainedByteReservation(ctx)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	equalityReservation := newRetainedByteReservation(ctx)
	if err := equalityReservation.Reserve(2 * valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve two nested Equality frames: %v", err)
	}

	secondFrameFailure := errors.New("second Equality frame cleanup pending")
	sourceFailure := errors.New("Group source cleanup pending across Equality frames")
	firstFrameChild := &groupClosePanicOnceIterator{}
	secondFrameChild := &groupCloseRetryingIterator{failure: secondFrameFailure}
	sourceChild := &groupCloseRetryingIterator{failure: sourceFailure}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{
				{leftTableIterator: firstFrameChild},
				{rightTableIterator: secondFrameChild},
			},
			pendingReservation: equalityReservation,
		},
		inner: sourceChild,
		retainedReservation: groupReservation,
		resourceContext: ctx,
	}

	firstErr := iterator.Close()
	for _, want := range []error{secondFrameFailure, sourceFailure} {
		if !errors.Is(firstErr, want) {
			t.Fatalf("first Close() = %v, want %v", firstErr, want)
		}
	}
	if !strings.Contains(firstErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") {
		t.Fatalf("first Close() = %v, want first-frame panic diagnostic", firstErr)
	}
	if firstFrameChild.closeCalls != 1 || secondFrameChild.closeCalls != 1 ||
		!secondFrameChild.pending || sourceChild.closeCalls != 1 || !sourceChild.pending ||
		iterator.candidateEquality == nil || len(iterator.candidateEquality.pending) != 2 {
		t.Fatalf("first cleanup: frame1=%d frame2=(%d,%t) source=(%d,%t) equality=%p",
			firstFrameChild.closeCalls, secondFrameChild.closeCalls, secondFrameChild.pending,
			sourceChild.closeCalls, sourceChild.pending, iterator.candidateEquality)
	}
	if equalityReservation.Bytes() != 2*valueEqualityPairRetainedBytes ||
		groupReservation.Bytes() != 0 || ctx.BytesConsumed() != 2*valueEqualityPairRetainedBytes {
		t.Fatalf("first reservations: equality=%d group=%d consumed=%d",
			equalityReservation.Bytes(), groupReservation.Bytes(), ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if secondErr == nil ||
		!strings.Contains(secondErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		errors.Is(secondErr, secondFrameFailure) || errors.Is(secondErr, sourceFailure) {
		t.Fatalf("second Close() = %v, want only cached first-frame panic diagnostic", secondErr)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil ||
		firstFrameChild.closeCalls != 1 || secondFrameChild.closeCalls != 2 || secondFrameChild.pending ||
		sourceChild.closeCalls != 2 || sourceChild.pending {
		t.Fatalf("retry cleanup: equality=%p inner=%p frame1=%d frame2=(%d,%t) source=(%d,%t)",
			iterator.candidateEquality, iterator.inner, firstFrameChild.closeCalls,
			secondFrameChild.closeCalls, secondFrameChild.pending, sourceChild.closeCalls, sourceChild.pending)
	}
	if equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		groupReservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservations: equality=%d context=%p group=%d consumed=%d",
			equalityReservation.Bytes(), equalityReservation.Context(),
			groupReservation.Bytes(), ctx.BytesConsumed())
	}

	thirdErr := iterator.Close()
	if thirdErr == nil ||
		!strings.Contains(thirdErr.Error(), "table iterator Close panicked: nested equality cursor Close exploded") ||
		firstFrameChild.closeCalls != 1 || secondFrameChild.closeCalls != 2 || sourceChild.closeCalls != 2 {
		t.Fatalf("terminal Close() = %v, calls frame1=%d frame2=%d source=%d; want cached diagnostic without replay",
			thirdErr, firstFrameChild.closeCalls, secondFrameChild.closeCalls, sourceChild.closeCalls)
	}
}


func TestGroupClearActiveGroupRetainsReservationAfterRefundFailure(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(64); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to create aggregate/token mismatch")
	}
	source := &groupCloseCountingIterator{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		retainedReservation: reservation,
		resourceContext: context,
		activeKeyBytes: 64,
		active: true,
	}

	iterator.clearActiveGroup()
	if !errors.Is(iterator.terminalReservationErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("terminal reservation error = %v, want retained-resource cleanup diagnostic", iterator.terminalReservationErr)
	}
	if iterator.terminalErr != nil {
		t.Fatalf("terminal read error = %v, want nil for a reservation cleanup failure", iterator.terminalErr)
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 64 {
		t.Fatalf("failed partial refund lost ownership: reservation=%p bytes=%d",
			iterator.retainedReservation, reservation.Bytes())
	}
	if iterator.activeKeyBytes != 0 || iterator.active {
		t.Fatalf("active checkpoint not cleared: key bytes=%d active=%t", iterator.activeKeyBytes, iterator.active)
	}

	firstCloseErr := iterator.Close()
	if firstCloseErr == nil || !strings.Contains(firstCloseErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close() = %v, want retryable full-token refund diagnostic", firstCloseErr)
	}
	if iterator.retainedReservation != reservation || source.closeCalls != 1 {
		t.Fatalf("first Close lost ownership or skipped source cleanup: reservation=%p source calls=%d",
			iterator.retainedReservation, source.closeCalls)
	}

	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate balance: %v", err)
	}
	secondCloseErr := iterator.Close()
	if secondCloseErr != nil {
		t.Fatalf("second Close() = %v, want successful retry without replaying recovered refund history", secondCloseErr)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 ||
		source.closeCalls != 1 || context.BytesConsumed() != 0 {
		t.Fatalf("retry state: reservation=%p bytes=%d source calls=%d consumed=%d",
			iterator.retainedReservation, reservation.Bytes(), source.closeCalls, context.BytesConsumed())
	}
	if !iterator.reservationGroupCompletionHistoryRequired {
		t.Fatal("recovered unpublished-group refund lost its closed-Next diagnostic requirement")
	}
	// The deferred terminal refund failure is independent from the Close
	// retry diagnostic and must remain visible through the post-close Next API.
	_, nextOK, nextErr := iterator.Next(context)
	if nextOK || nextErr == nil || !errors.Is(nextErr, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(nextErr.Error(), "group completed reservation release") {
		t.Fatalf("Next after recovered Close = (ok=%t, err=%v), want cached terminal refund diagnostic (publishedByGroupCompletion=%t reservationHistory=%v retainedReservation=%p terminalReservationErr=%v)",
			nextOK, nextErr, iterator.terminalReservationErrFromGroupCompletion, iterator.reservationReleaseHistoryErr,
			iterator.retainedReservation, iterator.terminalReservationErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("post-close Next replayed source Close %d times", source.closeCalls)
	}
}


func TestGroupCloseRetriesNestedEqualityAndGroupReservationIndependently(t *testing.T) {
	groupContext := NewEvaluationContextWithLimits(nil, 10, 256)
	var groupReleaseEvents []retainedByteReservationReleaseObservation
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(event retainedByteReservationReleaseObservation) {
		if event.context != groupContext {
			return
		}
		groupReleaseEvents = append(groupReleaseEvents, event)
	})
	defer restoreReleaseObserver()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Group reservation lifecycle events: %+v", groupReleaseEvents)
		}
	})
	groupReservation := newRetainedByteReservation(groupContext)
	if err := groupReservation.Reserve(64); err != nil {
		t.Fatalf("reserve Group bytes: %v", err)
	}
	// Keep Equality's token on a separate ledger so its successful refund is
	// independent from the deliberately damaged Group aggregate balance.
	equalityContext := NewEvaluationContextWithLimits(nil, 10, 1024)
	equalityReservation := newRetainedByteReservation(equalityContext)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}
	if !groupContext.releaseBytes(64) {
		t.Fatal("failed to inject Group aggregate/token mismatch")
	}

	childFailure := errors.New("Group nested Equality child cleanup pending")
	equalityChild := &groupCloseRetryingIterator{failure: childFailure}
	source := &groupCloseCountingIterator{}
	iterator := &localGroupStreamingIterator{
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: equalityChild}},
			pendingReservation: equalityReservation,
		},
		inner: source,
		retainedReservation: groupReservation,
		resourceContext: groupContext,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childFailure) ||
		!strings.Contains(firstErr.Error(), "group retained reservation release") {
		t.Fatalf("first Close=%v, want nested Equality and Group refund failures", firstErr)
	}
	if iterator.candidateEquality == nil || equalityChild.closeCalls != 1 || !equalityChild.pending ||
		iterator.candidateEquality.pendingReservation != equalityReservation ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes ||
		iterator.inner != nil || source.closeCalls != 1 {
		t.Fatalf("first cleanup ownership: equality=%p child=(%d,%t) token=%p/%d source=%p/%d",
			iterator.candidateEquality, equalityChild.closeCalls, equalityChild.pending,
			iterator.candidateEquality.pendingReservation, equalityReservation.Bytes(),
			iterator.inner, source.closeCalls)
	}
	if iterator.retainedReservation != groupReservation || groupReservation.Bytes() != 64 ||
		groupContext.BytesConsumed() != 0 || equalityContext.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("first ledgers: group token=%p/%d consumed=%d equality consumed=%d",
			iterator.retainedReservation, groupReservation.Bytes(), groupContext.BytesConsumed(),
			equalityContext.BytesConsumed())
	}

	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "group retained reservation release") ||
		errors.Is(secondErr, childFailure) {
		t.Fatalf("second Close=%v, want only Group reservation retry diagnostic", secondErr)
	}
	if iterator.candidateEquality != nil || equalityChild.pending || equalityChild.closeCalls != 2 ||
		equalityReservation.Bytes() != 0 || equalityReservation.Context() != nil ||
		equalityContext.BytesConsumed() != 0 || source.closeCalls != 1 || iterator.inner != nil {
		t.Fatalf("second cleanup: equality=%p child=(%d,%t) equality token=%d context=%p consumed=%d source=%d",
			iterator.candidateEquality, equalityChild.closeCalls, equalityChild.pending,
			equalityReservation.Bytes(), equalityReservation.Context(), equalityContext.BytesConsumed(),
			source.closeCalls)
	}
	if iterator.retainedReservation != groupReservation || groupReservation.Bytes() != 64 {
		t.Fatalf("second Close lost Group reservation: owner=%p bytes=%d",
			iterator.retainedReservation, groupReservation.Bytes())
	}

	if err := groupContext.consumeBytes(64); err != nil {
		t.Fatalf("repair Group aggregate balance: %v", err)
	}
	if got := groupContext.BytesConsumed(); got != 64 {
		t.Fatalf("repaired Group aggregate balance=%d, want 64 before token retry", got)
	}
	if groupReservation.Context() != groupContext || groupReservation.Bytes() != 64 {
		t.Fatalf("Group reservation owner after ledger repair=(%p,%d), want (%p,64)",
			groupReservation.Context(), groupReservation.Bytes(), groupContext)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after Group ledger repair=%v; Group-context reservation events: %+v", err, groupReleaseEvents)
	}
	if len(groupReleaseEvents) != 4 {
		t.Fatalf("Group reservation event count=%d, want Reserve + two failed Release attempts + successful Release: %+v", len(groupReleaseEvents), groupReleaseEvents)
	}
	for i, event := range groupReleaseEvents {
		if event.reservation != groupReservation || event.bytes != 64 {
			t.Fatalf("Group reservation event %d changed token/byte ownership: %+v", i, event)
		}
	}
	if reserve := groupReleaseEvents[0]; reserve.operation != "reserve" || reserve.before != 0 || reserve.after != 64 || reserve.err != nil {
		t.Fatalf("initial Group reservation event=%+v, want reserve 0->64", reserve)
	}
	for i := 1; i <= 2; i++ {
		event := groupReleaseEvents[i]
		if event.operation != "release" || event.before != 0 || event.after != 0 || event.err == nil {
			t.Fatalf("failed Group release event %d=%+v, want failed 64-byte refund at balance 0", i, event)
		}
	}
	if release := groupReleaseEvents[3]; release.operation != "release" || release.before != 64 || release.after != 0 || release.err != nil {
		t.Fatalf("recovered Group release event=%+v, want successful 64->0", release)
	}
	if iterator.retainedReservation != nil || groupReservation.Bytes() != 0 ||
		groupReservation.Context() != nil || groupContext.BytesConsumed() != 0 ||
		iterator.candidateEquality != nil || equalityChild.closeCalls != 2 || source.closeCalls != 1 {
		t.Fatalf("recovered cleanup: group token=%p/%d context=%p consumed=%d equality=%p child=%d source=%d",
			iterator.retainedReservation, groupReservation.Bytes(), groupReservation.Context(),
			groupContext.BytesConsumed(), iterator.candidateEquality, equalityChild.closeCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("fourth Close=%v, want idempotent success", err)
	}
	if equalityChild.closeCalls != 2 || source.closeCalls != 1 ||
		groupContext.BytesConsumed() != 0 || equalityContext.BytesConsumed() != 0 {
		t.Fatalf("idempotent Close replayed cleanup: equality=%d source=%d group=%d equality bytes=%d",
			equalityChild.closeCalls, source.closeCalls, groupContext.BytesConsumed(), equalityContext.BytesConsumed())
	}
}


func TestGroupLazyCloseRetriesReservationRefundWithoutHistoricalError(t *testing.T) {
	cases := []struct {
		name string
		attach func(*groupLazyIterator, *retainedByteReservation)
	}{
		{
			name: "source reservation",
			attach: func(iterator *groupLazyIterator, reservation *retainedByteReservation) {
				iterator.sourceReservation = reservation
			},
		},
		{
			name: "materialized reservation",
			attach: func(iterator *groupLazyIterator, reservation *retainedByteReservation) {
				iterator.materializedReservation = reservation
			},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, 256)
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(64); err != nil {
				t.Fatalf("Reserve: %v", err)
			}
			if !ctx.releaseBytes(64) {
				t.Fatal("failed to create aggregate/token mismatch")
			}
			iterator := &groupLazyIterator{}
			test.attach(iterator, reservation)

			firstErr := iterator.Close()
			if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
				t.Fatalf("first Close=%v, want retryable retained-resource cleanup error", firstErr)
			}
			if reservation.Bytes() != 64 || reservation.Context() != ctx {
				t.Fatalf("failed refund lost reservation: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
			}
			if test.name == "source reservation" && iterator.sourceReservation != reservation {
				t.Fatal("failed source refund detached its reservation")
			}
			if test.name == "materialized reservation" && iterator.materializedReservation != reservation {
				t.Fatal("failed materialized refund detached its reservation")
			}

			if err := ctx.consumeBytes(64); err != nil {
				t.Fatalf("repair aggregate balance: %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close after ledger repair=%v, want successful retry without historical refund error", err)
			}
			if reservation.Bytes() != 0 || reservation.Context() != nil || ctx.BytesConsumed() != 0 {
				t.Fatalf("reservation after retry: bytes=%d context=%p consumed=%d",
					reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
			}
			if iterator.sourceReservation != nil || iterator.materializedReservation != nil {
				t.Fatalf("successful retry retained reservations: source=%p materialized=%p",
					iterator.sourceReservation, iterator.materializedReservation)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("third Close=%v, want idempotent success", err)
			}
		})
	}
}


// A closed LocalGroup can retain both the current refund attempt and an older
// refund failure. Repeated Next calls must report both diagnostics without
// requiring a second cleanup attempt.
func TestGroupLocalClosedNextPreservesBothReservationDiagnostics(t *testing.T) {
	currentFailure := errors.New("current LocalGroup reservation refund failure")
	historicalFailure := errors.New("historical LocalGroup reservation refund failure")
	iterator := &localGroupStreamingIterator{
		closed: true,
		reservationReleaseErr: currentFailure,
		reservationReleaseHistoryErr: historicalFailure,
	}

	for attempt := 1; attempt <= 2; attempt++ {
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, currentFailure) || !errors.Is(err, historicalFailure) {
			t.Fatalf("closed Next #%d=(ok=%t, err=%v), want both current and historical refund diagnostics",
				attempt, ok, err)
		}
	}
}

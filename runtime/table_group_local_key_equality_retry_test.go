package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type groupRetryKeyIterator struct {
	row Value
	cancel context.CancelFunc
	closeCancel context.CancelFunc
	delivered bool
	nextCalls int
	closeCalls int
	closeErr error
	closeErrOnce bool
	closeFailed bool
}

func (it *groupRetryKeyIterator) Next(ctx *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if err := ctx.HostContext().Err(); err != nil {
		return Value{}, false, err
	}
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	if it.cancel != nil {
		it.cancel()
	}
	return it.row, true, nil
}

func (it *groupRetryKeyIterator) Close() error {
	it.closeCalls++
	if it.closeCancel != nil {
		it.closeCancel()
	}
	err := it.closeErr
	if it.closeErrOnce && err != nil {
		it.closeErr = nil
		it.closeFailed = true
		return err
	}
	it.closeFailed = false
	return err
}

func (it *groupRetryKeyIterator) tableIteratorCleanupPending() bool {
	// The first one-shot failure interrupts cleanup. Keep ownership until a
	// later Close call succeeds; consuming the error alone is not completion.
	return it.closeFailed
}

func TestGroupLocalStreamingResumesNestedKeyEqualityAfterCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation", ok, firstErr)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("nested iterator factories left=%d right=%d, want one each (comparison state must resume)", leftFactoryCalls, rightFactoryCalls)
	}
	if leftIterator.nextCalls != 2 || rightIterator.nextCalls != 2 {
		t.Fatalf("nested iterator Next calls left=%d right=%d, want 2 each", leftIterator.nextCalls, rightIterator.nextCalls)
	}

	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly once", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("group iterator Close: %v", err)
	}
}

func TestGroupLocalStreamingClosePropagatesPendingKeyEqualityErrors(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCloseErr := errors.New("left nested key close failed")
	rightCloseErr := errors.New("right nested key close failed")
	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel, closeErr: leftCloseErr}
	rightIterator := &groupRetryKeyIterator{row: nestedRow, closeErr: rightCloseErr}
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return leftIterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return rightIterator, nil })
	if err != nil {
		t.Fatal(err)
	}
	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, _, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if !errors.Is(firstErr, context.Canceled) { t.Fatalf("first Next error=%v, want cancellation", firstErr) }

	closeErr := iterator.Close()
	if !errors.Is(closeErr, leftCloseErr) || !errors.Is(closeErr, rightCloseErr) {
		t.Fatalf("Close error=%v, want both nested iterator close failures", closeErr)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly once", leftIterator.closeCalls, rightIterator.closeCalls)
	}
}


type p2307CompletedEqualityCleanupIterator struct {
	closeCalls int
	closeErr error
}
func (it *p2307CompletedEqualityCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *p2307CompletedEqualityCleanupIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}
func (it *p2307CompletedEqualityCleanupIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestGroupClosePreservesCompletedEqualityDiagnosticAlongsideReservationRetry(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1024)
	const retainedBytes int64 = 64
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	if !ctx.releaseBytes(retainedBytes) {
		t.Fatal("failed to inject Group reservation ledger mismatch")
	}

	equalityCloseErr := errors.New("completed nested equality cleanup diagnostic")
	equalityIterator := &p2307CompletedEqualityCleanupIterator{closeErr: equalityCloseErr}
	equality := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: equalityIterator}}}
	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner: source, candidateEquality: equality,
		retainedReservation: reservation, resourceContext: ctx,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, equalityCloseErr) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want completed Equality diagnostic and reservation cleanup failure", firstErr)
	}
	if iterator.candidateEquality != nil || iterator.retainedReservation != reservation ||
		reservation.Context() != ctx || reservation.Bytes() != retainedBytes ||
		equalityIterator.closeCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("first Close state: equality=%p reservation=%p owner=%p bytes=%d equality closes=%d source closes=%d",
			iterator.candidateEquality, iterator.retainedReservation, reservation.Context(),
			reservation.Bytes(), equalityIterator.closeCalls, source.closeCalls)
	}

	if err := ctx.consumeBytes(retainedBytes); err != nil {
		t.Fatalf("repair context ledger: %v", err)
	}
	retryErr := iterator.Close()
	if !errors.Is(retryErr, equalityCloseErr) || errors.Is(retryErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered Close=%v, want only the completed Equality diagnostic (the repaired refund error is attempt-local); terminalReservationErr=%v closeErr=%v reservationReleaseErr=%v reservationReleaseHistoryErr=%v candidateEquality=%p retainedReservation=%p owner=%p bytes=%d contextBytes=%d", retryErr, iterator.terminalReservationErr, iterator.closeErr, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr, iterator.candidateEquality, iterator.retainedReservation, reservation.Context(), reservation.Bytes(), ctx.BytesConsumed())
	}
	if iterator.retainedReservation != nil || reservation.Context() != nil ||
		reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered reservation: token=%p owner=%p bytes=%d context bytes=%d",
			iterator.retainedReservation, reservation.Context(), reservation.Bytes(), ctx.BytesConsumed())
	}
	if equalityIterator.closeCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("cleanup replayed: equality closes=%d source closes=%d, want 1/1",
			equalityIterator.closeCalls, source.closeCalls)
	}
	if err := iterator.Close(); !errors.Is(err, equalityCloseErr) ||
		errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("repeated Close=%v, want only the stable completed Equality diagnostic", err)
	}
	if equalityIterator.closeCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("repeated Close replayed completed cleanup: equality=%d source=%d",
			equalityIterator.closeCalls, source.closeCalls)
	}
}


// P10-2308 covers a partial ownership handoff across the Group checkpoint and
// its nested key comparer. The outer Group reservation fits in the first
// destination, but the independent Equality reservation does not. A later
// context must accept both transfers without losing either checkpoint.
func TestGroupLocalStreamingRetriesPartialTransferAcrossNestedEqualityReservation(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	outerReservation := newRetainedByteReservation(origin)
	const outerBytes int64 = 96 // two row slots plus active and candidate key vectors
	if err := outerReservation.Reserve(outerBytes); err != nil {
		t.Fatalf("reserve Group checkpoint: %v", err)
	}
	equalityReservation := newRetainedByteReservation(origin)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	lookahead := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	iterator := &localGroupStreamingIterator{
		inner: &sliceTableIterator{},
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 24,
		activeRows: []Value{first},
		candidate: lookahead,
		hasCandidate: true,
		candidateCharged: true,
		candidateKeys: []Value{NumberFromInt64(1)},
		candidateKeysReady: true,
		candidateKeyBytes: 24,
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{left: NumberFromInt64(1), right: NumberFromInt64(1)}},
			pendingReservation: equalityReservation,
		},
		retainedReservation: outerReservation,
		resourceContext: origin,
	}

	partial := NewEvaluationContextWithLimits(nil, 100, outerBytes)
	if _, ok, err := iterator.Next(partial); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("partial transfer Next=(ok=%t, err=%v), want nested Equality byte-limit error", ok, err)
	}
	if outerReservation.Context() != partial || outerReservation.Bytes() != outerBytes {
		t.Fatalf("Group reservation owner=%p bytes=%d, want partial context/%d",
			outerReservation.Context(), outerReservation.Bytes(), outerBytes)
	}
	if equalityReservation.Context() != origin || equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("Equality reservation owner=%p bytes=%d, want origin/%d",
			equalityReservation.Context(), equalityReservation.Bytes(), valueEqualityPairRetainedBytes)
	}
	if partial.BytesConsumed() != outerBytes || origin.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("balances after partial transfer: origin=%d partial=%d, want %d/%d",
			origin.BytesConsumed(), partial.BytesConsumed(), valueEqualityPairRetainedBytes, outerBytes)
	}
	if iterator.candidateEquality == nil || iterator.candidateCompareIndex != 0 || !iterator.hasCandidate {
		t.Fatal("partial handoff discarded the nested comparison or lookahead checkpoint")
	}

	retry := NewEvaluationContextWithLimits(nil, 100, outerBytes+valueEqualityPairRetainedBytes)
	row, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("complete transfer retry=(ok=%t, err=%v), want grouped row", ok, err)
	}
	if key, found := row.Field("key"); !found || key.String() != "1" {
		t.Fatalf("grouped key=%v found=%t, want 1", key, found)
	}
	if outerReservation.Context() != nil || outerReservation.Bytes() != 0 ||
		equalityReservation.Context() != nil || equalityReservation.Bytes() != 0 {
		t.Fatalf("reservations after completed group: Group=%p/%d Equality=%p/%d, want released",
			outerReservation.Context(), outerReservation.Bytes(),
			equalityReservation.Context(), equalityReservation.Bytes())
	}
	if origin.BytesConsumed() != 0 || partial.BytesConsumed() != 0 || retry.BytesConsumed() != 0 {
		t.Fatalf("context balances after completion: origin=%d partial=%d retry=%d, want all zero",
			origin.BytesConsumed(), partial.BytesConsumed(), retry.BytesConsumed())
	}
	if iterator.candidateEquality != nil || iterator.retainedReservation != nil {
		t.Fatal("completed Group retained nested Equality or Group reservation ownership")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after final group=(ok=%t, err=%v), want EOF", ok, err)
	}
}


// P10-2310 verifies that Close releases both independently owned reservations
// after the Group checkpoint transferred but the nested Equality frame did not.
func TestGroupCloseReleasesReservationsAfterPartialEqualityHandoff(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	outerReservation := newRetainedByteReservation(origin)
	const outerBytes int64 = 96
	if err := outerReservation.Reserve(outerBytes); err != nil {
		t.Fatalf("reserve Group checkpoint: %v", err)
	}
	equalityReservation := newRetainedByteReservation(origin)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	lookahead := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})
	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 24,
		activeRows: []Value{first},
		candidate: lookahead,
		hasCandidate: true,
		candidateCharged: true,
		candidateKeys: []Value{NumberFromInt64(1)},
		candidateKeysReady: true,
		candidateKeyBytes: 24,
		candidateEquality: &valueEqualityState{
			pending: []valueEqualityPair{{left: NumberFromInt64(1), right: NumberFromInt64(1)}},
			pendingReservation: equalityReservation,
		},
		retainedReservation: outerReservation,
		resourceContext: origin,
	}

	partial := NewEvaluationContextWithLimits(nil, 100, outerBytes)
	if _, ok, err := iterator.Next(partial); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("partial transfer Next=(ok=%t, err=%v), want nested Equality byte-limit error", ok, err)
	}
	if outerReservation.Context() != partial || equalityReservation.Context() != origin {
		t.Fatalf("partial owners: Group=%p Equality=%p, want partial/origin", outerReservation.Context(), equalityReservation.Context())
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after partial handoff: %v", err)
	}
	if iterator.retainedReservation != nil || iterator.candidateEquality != nil {
		t.Fatal("Close retained Group or nested Equality ownership handles")
	}
	if outerReservation.Context() != nil || outerReservation.Bytes() != 0 ||
		equalityReservation.Context() != nil || equalityReservation.Bytes() != 0 {
		t.Fatalf("reservations after Close: Group=%p/%d Equality=%p/%d, want released",
			outerReservation.Context(), outerReservation.Bytes(),
			equalityReservation.Context(), equalityReservation.Bytes())
	}
	if origin.BytesConsumed() != 0 || partial.BytesConsumed() != 0 {
		t.Fatalf("context balances after Close: origin=%d partial=%d, want zero",
			origin.BytesConsumed(), partial.BytesConsumed())
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if source.closeCalls != 1 || origin.BytesConsumed() != 0 || partial.BytesConsumed() != 0 {
		t.Fatalf("repeated Close changed cleanup: source closes=%d origin=%d partial=%d",
			source.closeCalls, origin.BytesConsumed(), partial.BytesConsumed())
	}
}


// P10-2311 composes a partial reservation handoff with retryable nested
// Equality child cleanup. Group ownership can finish while Equality remains
// attached to its original context until the nested child is closed.
func TestGroupCloseRetriesNestedEqualityAfterPartialReservationHandoff(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	outerReservation := newRetainedByteReservation(origin)
	const outerBytes int64 = 96
	if err := outerReservation.Reserve(outerBytes); err != nil {
		t.Fatalf("reserve Group checkpoint: %v", err)
	}
	equalityReservation := newRetainedByteReservation(origin)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	childErr := errors.New("nested Equality child cleanup pending")
	child := &matrixEqualityCleanupIterator{pending: true, firstErr: childErr}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: equalityReservation,
	}
	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 24,
		activeRows: []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		candidate: mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		hasCandidate: true,
		candidateCharged: true,
		candidateKeys: []Value{NumberFromInt64(1)},
		candidateKeysReady: true,
		candidateKeyBytes: 24,
		candidateEquality: equality,
		retainedReservation: outerReservation,
		resourceContext: origin,
	}

	partial := NewEvaluationContextWithLimits(nil, 100, outerBytes)
	if _, ok, err := iterator.Next(partial); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("partial transfer Next=(ok=%t, err=%v), want nested Equality byte-limit error", ok, err)
	}
	if outerReservation.Context() != partial || equalityReservation.Context() != origin {
		t.Fatalf("partial owners: Group=%p Equality=%p, want partial/origin",
			outerReservation.Context(), equalityReservation.Context())
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childErr) {
		t.Fatalf("first Close=%v, want nested child cleanup diagnostic", firstErr)
	}
	if iterator.retainedReservation != nil || outerReservation.Context() != nil || outerReservation.Bytes() != 0 {
		t.Fatalf("Group reservation remains after first Close: handle=%p owner=%p bytes=%d",
			iterator.retainedReservation, outerReservation.Context(), outerReservation.Bytes())
	}
	if iterator.candidateEquality != equality || equalityReservation.Context() != origin ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("nested Equality ownership lost after first Close: state=%p token owner=%p bytes=%d",
			iterator.candidateEquality, equalityReservation.Context(), equalityReservation.Bytes())
	}
	if origin.BytesConsumed() != valueEqualityPairRetainedBytes || partial.BytesConsumed() != 0 {
		t.Fatalf("balances after first Close: origin=%d partial=%d, want Equality bytes/zero",
			origin.BytesConsumed(), partial.BytesConsumed())
	}
	if child.calls != 1 || source.closeCalls != 1 {
		t.Fatalf("first cleanup calls: Equality child=%d source=%d, want 1/1", child.calls, source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry after nested child completion: %v", err)
	}
	if iterator.candidateEquality != nil || equalityReservation.Context() != nil ||
		equalityReservation.Bytes() != 0 || origin.BytesConsumed() != 0 || partial.BytesConsumed() != 0 {
		t.Fatalf("retry did not release nested ownership: state=%p token=%p/%d origin=%d partial=%d",
			iterator.candidateEquality, equalityReservation.Context(), equalityReservation.Bytes(),
			origin.BytesConsumed(), partial.BytesConsumed())
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("retry cleanup calls: Equality child=%d source=%d, want 2/1", child.calls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated terminal Close: %v", err)
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("terminal Close replayed cleanup: Equality child=%d source=%d", child.calls, source.closeCalls)
	}
}


// P10-2312 combines independent Group refund failure with retryable nested
// Equality cleanup after a partial reservation handoff.
func TestGroupCloseRetriesNestedEqualityAndReservationAfterPartialHandoff(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	outerReservation := newRetainedByteReservation(origin)
	const outerBytes int64 = 96
	if err := outerReservation.Reserve(outerBytes); err != nil {
		t.Fatalf("reserve Group checkpoint: %v", err)
	}
	equalityReservation := newRetainedByteReservation(origin)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}

	childErr := errors.New("nested Equality cleanup pending alongside Group refund failure")
	child := &matrixEqualityCleanupIterator{pending: true, firstErr: childErr}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: child}},
		pendingReservation: equalityReservation,
	}
	source := &p2004GroupCandidateSource{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 24,
		activeRows: []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		candidate: mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		hasCandidate: true,
		candidateCharged: true,
		candidateKeys: []Value{NumberFromInt64(1)},
		candidateKeysReady: true,
		candidateKeyBytes: 24,
		candidateEquality: equality,
		retainedReservation: outerReservation,
		resourceContext: origin,
	}

	partial := NewEvaluationContextWithLimits(nil, 100, outerBytes)
	if _, ok, err := iterator.Next(partial); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("partial transfer Next=(ok=%t, err=%v), want nested Equality byte-limit error", ok, err)
	}
	if outerReservation.Context() != partial || equalityReservation.Context() != origin {
		t.Fatalf("partial owners: Group=%p Equality=%p, want partial/origin",
			outerReservation.Context(), equalityReservation.Context())
	}
	// Corrupt only the destination aggregate balance after transfer so Group
	// refund fails independently of the nested Equality child's Close.
	if !partial.releaseBytes(outerBytes) {
		t.Fatal("failed to inject Group destination accounting mismatch")
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, childErr) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want nested Equality and Group refund failures", firstErr)
	}
	if iterator.retainedReservation != outerReservation || outerReservation.Context() != partial ||
		outerReservation.Bytes() != outerBytes {
		t.Fatalf("Group ownership lost after failed refund: handle=%p owner=%p bytes=%d",
			iterator.retainedReservation, outerReservation.Context(), outerReservation.Bytes())
	}
	if iterator.candidateEquality != equality || equalityReservation.Context() != origin ||
		equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("Equality ownership lost after child failure: state=%p owner=%p bytes=%d",
			iterator.candidateEquality, equalityReservation.Context(), equalityReservation.Bytes())
	}
	if child.calls != 1 || !child.pending || source.closeCalls != 1 {
		t.Fatalf("first cleanup: child calls=%d pending=%t source calls=%d, want 1/true/1",
			child.calls, child.pending, source.closeCalls)
	}
	if iterator.reservationDirectCloseHistoryRequired {
		t.Fatal("refund concurrent with pending Equality cleanup was incorrectly promoted to direct-Close history")
	}
	if partial.BytesConsumed() != 0 || origin.BytesConsumed() != valueEqualityPairRetainedBytes {
		t.Fatalf("balances after failed cleanup: partial=%d origin=%d, want 0/Equality bytes",
			partial.BytesConsumed(), origin.BytesConsumed())
	}

	// Restore the destination aggregate balance. The next Close must finish
	// both independent owners and clear both attempt-local failures: the Group
	// refund and the nested child's retryable Close have now succeeded.
	if err := partial.consumeBytes(outerBytes); err != nil {
		t.Fatalf("restore destination aggregate balance: %v", err)
	}
	if got := partial.BytesConsumed(); got != outerBytes {
		t.Fatalf("restored destination balance=%d, want %d before retry", got, outerBytes)
	}
	var releaseObservations []retainedByteReservationReleaseObservation
	restoreObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		releaseObservations = append(releaseObservations, observation)
	})
	secondErr := iterator.Close()
	restoreObserver()
	if secondErr != nil {
		var diagnostics strings.Builder
		for _, observation := range releaseObservations {
			fmt.Fprintf(&diagnostics, " [token=%p owner=%p bytes=%d before=%d after=%d err=%v]",
				observation.reservation, observation.context, observation.bytes,
				observation.before, observation.after, observation.err)
		}
		t.Fatalf("second Close=%v, want successful cleanup after both retries; partial=%p balance=%d token=%p owner=%p bytes=%d observations:%s",
			secondErr, partial, partial.BytesConsumed(), outerReservation,
			outerReservation.Context(), outerReservation.Bytes(), diagnostics.String())
	}
	if iterator.pendingChildErr != nil || iterator.candidateEquality != nil ||
		iterator.retainedReservation != nil || outerReservation.Context() != nil ||
		equalityReservation.Context() != nil || outerReservation.Bytes() != 0 ||
		equalityReservation.Bytes() != 0 {
		t.Fatalf("retry retained ownership: pending=%v Equality=%p Group=%p tokens=%p/%p",
			iterator.pendingChildErr, iterator.candidateEquality, iterator.retainedReservation,
			equalityReservation.Context(), outerReservation.Context())
	}
	if partial.BytesConsumed() != 0 || origin.BytesConsumed() != 0 {
		t.Fatalf("balances after recovered cleanup: partial=%d origin=%d, want zero",
			partial.BytesConsumed(), origin.BytesConsumed())
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("retry cleanup calls: child=%d source=%d, want 2/1", child.calls, source.closeCalls)
	}
	if thirdErr := iterator.Close(); thirdErr != nil {
		t.Fatalf("terminal Close=%v, want stable successful terminal cleanup", thirdErr)
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("terminal Close replayed cleanup: child=%d source=%d", child.calls, source.closeCalls)
	}
}


// P10-2313 ensures a canceled consumer cannot partially transfer either
// Group or nested Equality retained ownership before honoring cancellation.
func TestGroupCanceledNextKeepsGroupAndEqualityReservationsAtOrigin(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	outerReservation := newRetainedByteReservation(origin)
	const outerBytes int64 = 96
	if err := outerReservation.Reserve(outerBytes); err != nil {
		t.Fatalf("reserve Group checkpoint: %v", err)
	}
	equalityReservation := newRetainedByteReservation(origin)
	if err := equalityReservation.Reserve(valueEqualityPairRetainedBytes); err != nil {
		t.Fatalf("reserve nested Equality frame: %v", err)
	}
	source := &p2004GroupCandidateSource{}
	equality := &valueEqualityState{
		pending: []valueEqualityPair{{left: NumberFromInt64(1), right: NumberFromInt64(1)}},
		pendingReservation: equalityReservation,
	}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{NumberFromInt64(1)},
		activeKeyBytes: 24,
		activeRows: []Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)})},
		candidate: mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		hasCandidate: true,
		candidateCharged: true,
		candidateKeys: []Value{NumberFromInt64(1)},
		candidateKeysReady: true,
		candidateKeyBytes: 24,
		candidateEquality: equality,
		retainedReservation: outerReservation,
		resourceContext: origin,
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next=(ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if outerReservation.Context() != origin || equalityReservation.Context() != origin ||
		outerReservation.Bytes() != outerBytes || equalityReservation.Bytes() != valueEqualityPairRetainedBytes {
		t.Fatalf("canceled Next moved ownership: Group=%p/%d Equality=%p/%d",
			outerReservation.Context(), outerReservation.Bytes(),
			equalityReservation.Context(), equalityReservation.Bytes())
	}
	if origin.BytesConsumed() != outerBytes+valueEqualityPairRetainedBytes ||
		canceled.BytesConsumed() != 0 || source.nextCalls != 0 || source.closeCalls != 0 {
		t.Fatalf("canceled Next changed state: origin=%d canceled=%d source Next/Close=%d/%d",
			origin.BytesConsumed(), canceled.BytesConsumed(), source.nextCalls, source.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close after cancellation: %v", err)
	}
	if outerReservation.Context() != nil || equalityReservation.Context() != nil ||
		outerReservation.Bytes() != 0 || equalityReservation.Bytes() != 0 ||
		origin.BytesConsumed() != 0 || canceled.BytesConsumed() != 0 {
		t.Fatalf("Close left retained ownership: Group=%p/%d Equality=%p/%d contexts=%d/%d",
			outerReservation.Context(), outerReservation.Bytes(),
			equalityReservation.Context(), equalityReservation.Bytes(),
			origin.BytesConsumed(), canceled.BytesConsumed())
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	if source.closeCalls != 1 || origin.BytesConsumed() != 0 {
		t.Fatalf("repeated Close replayed cleanup: source closes=%d origin bytes=%d",
			source.closeCalls, origin.BytesConsumed())
	}
}


// P10-2314 cancels the host context from nested iterator cleanup, after
// Equality has computed its result but before Group commits that result.
func TestGroupLocalStreamingResumesCompletedEqualityAfterCleanupCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow, closeCancel: cancel}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	third := mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second, third})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after completed equality", ok, firstErr)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested cleanup calls left/right=%d/%d, want 1/1", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	inner := iterator.(*validatingTableIterator).inner.(*localGroupStreamingIterator)
	if inner.candidateEquality == nil || !inner.candidateEquality.done || !inner.candidateEquality.equal ||
		inner.candidateCompareIndex != 0 || !inner.hasCandidate {
		t.Fatalf("completed comparison checkpoint lost: equality=%#v compareIndex=%d hasCandidate=%t",
			inner.candidateEquality, inner.candidateCompareIndex, inner.hasCandidate)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row", ok, err)
	}
	if key, found := row.Field("key"); !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if inner.candidateEquality != nil || inner.candidateCompareIndex != 1 ||
		!inner.hasCandidate || inner.groupBoundary {
		t.Fatalf("completed comparison was not committed exactly once with its lookahead retained after group publication: equality=%p compareIndex=%d hasCandidate=%t boundary=%t",
			inner.candidateEquality, inner.candidateCompareIndex, inner.hasCandidate, inner.groupBoundary)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 ||
		leftIterator.nextCalls != 2 || rightIterator.nextCalls != 2 ||
		leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested comparison replayed: factories=%d/%d Next=%d/%d Close=%d/%d",
			leftFactoryCalls, rightFactoryCalls, leftIterator.nextCalls, rightIterator.nextCalls,
			leftIterator.closeCalls, rightIterator.closeCalls)
	}
	secondGroup, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group Next=(ok=%t, err=%v), want lookahead group", ok, err)
	}
	if key, found := secondGroup.Field("key"); !found || key.Kind() != KindNumber {
		t.Fatalf("second group key=%v found=%t, want scalar lookahead key", key, found)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("group Close: %v", err)
	}
}


// P10-2315 cancels from the right nested cursor's Next after the left
// cursor has already advanced. Equality must retain that asymmetric frontier.
func TestGroupLocalStreamingResumesNestedEqualityAfterRightCursorCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	leftIterator := &groupRetryKeyIterator{row: nestedRow}
	rightIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation during right cursor Next", ok, firstErr)
	}
	if leftIterator.nextCalls == 0 || rightIterator.nextCalls == 0 {
		t.Fatalf("comparison did not advance both cursors before cancellation: Next=%d/%d",
			leftIterator.nextCalls, rightIterator.nextCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row", ok, err)
	}
	if key, found := row.Field("key"); !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 ||
		leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested comparison replayed: factories=%d/%d Close=%d/%d",
			leftFactoryCalls, rightFactoryCalls, leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("group Close: %v", err)
	}
}


// P10-2316 verifies nested Equality cleanup can be retried independently
// after both child iterators report a transient Close failure.
func TestGroupLocalStreamingRetriesNestedEqualityCloseFailures(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCloseErr := errors.New("transient left nested close failure")
	rightCloseErr := errors.New("transient right nested close failure")
	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel, closeErr: leftCloseErr, closeErrOnce: true}
	rightIterator := &groupRetryKeyIterator{row: nestedRow, closeErr: rightCloseErr, closeErrOnce: true}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want cancellation after left nested row", ok, nextErr)
	}
	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, leftCloseErr) || !errors.Is(firstCloseErr, rightCloseErr) {
		t.Fatalf("first Close error=%v, want both transient nested failures", firstCloseErr)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("first cleanup calls left/right=%d/%d, want 1/1", leftIterator.closeCalls, rightIterator.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close after transient nested failures: %v", err)
	}
	if leftIterator.closeCalls != 2 || rightIterator.closeCalls != 2 {
		t.Fatalf("retry cleanup calls left/right=%d/%d, want 2/2", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("retry recreated nested iterators: factories left/right=%d/%d", leftFactoryCalls, rightFactoryCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent final Close: %v", err)
	}
	if leftIterator.closeCalls != 2 || rightIterator.closeCalls != 2 {
		t.Fatalf("final Close replayed completed cleanup: left/right=%d/%d", leftIterator.closeCalls, rightIterator.closeCalls)
	}
}


// P10-2317 verifies successful child cleanup is not replayed when its sibling
// fails and needs an independent retry.
func TestGroupLocalStreamingRetriesOnlyFailedNestedEqualityCleanup(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	leftCloseErr := errors.New("transient left nested close failure")
	leftIterator := &groupRetryKeyIterator{row: nestedRow, cancel: cancel, closeErr: leftCloseErr, closeErrOnce: true}
	rightIterator := &groupRetryKeyIterator{row: nestedRow}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(nextErr, context.Canceled) {
		t.Fatalf("Next=(ok=%t, err=%v), want cancellation during nested Equality", ok, nextErr)
	}
	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, leftCloseErr) {
		t.Fatalf("first Close error=%v, want left nested cleanup error", firstCloseErr)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("first cleanup calls left/right=%d/%d, want 1/1", leftIterator.closeCalls, rightIterator.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close after left nested cleanup failure: %v", err)
	}
	if leftIterator.closeCalls != 2 || rightIterator.closeCalls != 1 {
		t.Fatalf("retry cleanup calls left/right=%d/%d, want 2/1 (successful right cleanup must not replay)",
			leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("retry recreated nested iterators: factories left/right=%d/%d", leftFactoryCalls, rightFactoryCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("idempotent final Close: %v", err)
	}
	if leftIterator.closeCalls != 2 || rightIterator.closeCalls != 1 {
		t.Fatalf("final Close replayed completed cleanup: left/right=%d/%d", leftIterator.closeCalls, rightIterator.closeCalls)
	}
}


// P10-2318 exercises cancellation one table level below the Group key's
// immediate nested Equality iterators.
func TestGroupLocalStreamingResumesDeepNestedKeyEqualityAfterCancellation(t *testing.T) {
	deepRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	deepLeftIterator := &groupRetryKeyIterator{row: deepRow, cancel: cancel}
	deepRightIterator := &groupRetryKeyIterator{row: deepRow}
	deepLeftFactoryCalls, deepRightFactoryCalls := 0, 0
	deepLeft, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		deepLeftFactoryCalls++
		return deepLeftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	deepRight, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		deepRightFactoryCalls++
		return deepRightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	leftNestedRow := mustRecord(t, RecordField{Name: "child", Value: TableValue(deepLeft)})
	rightNestedRow := mustRecord(t, RecordField{Name: "child", Value: TableValue(deepRight)})
	leftIterator := &groupRetryKeyIterator{row: leftNestedRow}
	rightIterator := &groupRetryKeyIterator{row: rightNestedRow}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "child"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "child"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation in deeper nested Equality", ok, firstErr)
	}
	_, ok, err = iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want grouped row", ok, err)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 ||
		deepLeftFactoryCalls != 1 || deepRightFactoryCalls != 1 {
		t.Fatalf("nested factories outer=%d/%d deep=%d/%d, want one each",
			leftFactoryCalls, rightFactoryCalls, deepLeftFactoryCalls, deepRightFactoryCalls)
	}
	if deepLeftIterator.nextCalls != 2 || deepRightIterator.nextCalls != 2 {
		t.Fatalf("deep iterator Next calls left/right=%d/%d, want 2/2",
			deepLeftIterator.nextCalls, deepRightIterator.nextCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("group iterator Close: %v", err)
	}
}

// groupEqualityBoundaryContext becomes canceled only after the right nested
// iterator reports EOF. valueEqualityState can then finish and cache equality;
// the outer Group cancellation check observes cancellation immediately after
// the completed comparison returns.
type groupEqualityBoundaryContext struct {
	done        <-chan struct{}
	cancelAtEOF *bool
	cancel      func()
}

func newGroupEqualityBoundaryContext(cancelAtEOF *bool) *groupEqualityBoundaryContext {
	done := make(chan struct{})
	var once sync.Once
	return &groupEqualityBoundaryContext{
		done:        done,
		cancelAtEOF: cancelAtEOF,
		cancel:      func() { once.Do(func() { close(done) }) },
	}
}

func (ctx *groupEqualityBoundaryContext) Deadline() (time.Time, bool) { return time.Time{}, false }
func (ctx *groupEqualityBoundaryContext) Done() <-chan struct{} { return ctx.done }
func (ctx *groupEqualityBoundaryContext) Value(any) any { return nil }
func (ctx *groupEqualityBoundaryContext) Err() error {
	if ctx.cancelAtEOF != nil && *ctx.cancelAtEOF {
		ctx.cancel()
	}
	select {
	case <-ctx.done:
		return context.Canceled
	default:
		return nil
	}
}

type groupEqualityBoundaryIterator struct {
	row Value
	index int
	cancelAtEOF *bool
	closeCalls int
}

func (it *groupEqualityBoundaryIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index == 0 {
		it.index++
		return it.row, true, nil
	}
	if it.cancelAtEOF != nil {
		*it.cancelAtEOF = true
	}
	return Value{}, false, nil
}

func (it *groupEqualityBoundaryIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *groupEqualityBoundaryIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupLocalStreamingRetainsCompletedNestedEqualityAtCancellationBoundary(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	cancelAtEOF := false
	host := newGroupEqualityBoundaryContext(&cancelAtEOF)

	leftIterator := &groupEqualityBoundaryIterator{row: nestedRow}
	rightIterator := &groupEqualityBoundaryIterator{row: nestedRow, cancelAtEOF: &cancelAtEOF}
	leftFactoryCalls, rightFactoryCalls := 0, 0
	leftKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		leftFactoryCalls++
		return leftIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rightKey, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		rightFactoryCalls++
		return rightIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	first := mustRecord(t, RecordField{Name: "key", Value: TableValue(leftKey)})
	second := mustRecord(t, RecordField{Name: "key", Value: TableValue(rightKey)})
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{first, second})
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	groupIterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer groupIterator.Close()
	validating, ok := groupIterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("GroupLocalStreaming wrapper = %T, want validatingTableIterator", groupIterator)
	}
	iterator, ok := validating.inner.(*localGroupStreamingIterator)
	if !ok {
		t.Fatalf("GroupLocalStreaming inner iterator = %T", validating.inner)
	}

	firstContext := NewEvaluationContextWithContext(host)
	_, ok, err = groupIterator.Next(firstContext)
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%t, err=%v), want cancellation after completed equality", ok, err)
	}
	if iterator.closed {
		t.Fatal("GroupLocalStreaming closed after a context-scoped cancellation")
	}
	if iterator.candidateEquality == nil || !iterator.candidateEquality.done || !iterator.candidateEquality.equal {
		t.Fatal("completed nested equality checkpoint was not retained across cancellation")
	}
	equalityCheckpoint := iterator.candidateEquality
	reservation := iterator.retainedReservation
	// The Group token covers the active row, its active key vector, and the
	// lookahead candidate key vector at this cancellation boundary. Keep this
	// expectation aligned with TestGroupLocalStreamingRetainedReservationTransfersAcrossRetry.
	if reservation == nil || reservation.Context() != firstContext || reservation.Bytes() != 72 {
		t.Fatalf("retained reservation=%#v, want 72 bytes for active row and key checkpoints owned by canceled context", reservation)
	}
	// Nested structural equality owns additional reservations for its stack
	// and child table cursors. A rejected subtree handoff must preserve the
	// complete source ledger, not just the Group token's 72-byte balance.
	firstContextCharge := firstContext.BytesConsumed()
	if firstContextCharge < reservation.Bytes() {
		t.Fatalf("source context charge=%d is smaller than Group reservation=%d", firstContextCharge, reservation.Bytes())
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 71)
	if _, ok, retryErr := groupIterator.Next(tooSmall); ok || !errors.Is(retryErr, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer retry=(ok=%t, err=%v), want byte-limit error", ok, retryErr)
	}
	if iterator.candidateEquality != equalityCheckpoint || iterator.candidateEquality == nil ||
		!iterator.candidateEquality.done || iterator.retainedReservation != reservation ||
		reservation.Context() != firstContext || reservation.Bytes() != 72 ||
		firstContext.BytesConsumed() != firstContextCharge || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("failed transfer changed checkpoint or ownership: equality=%p wantEquality=%p done=%t equal=%t reservation=%p currentReservation=%p reservationContext=%p wantContext=%p reservationBytes=%d firstBytes=%d wantFirstBytes=%d destinationBytes=%d",
			iterator.candidateEquality,
			equalityCheckpoint,
			iterator.candidateEquality != nil && iterator.candidateEquality.done,
			iterator.candidateEquality != nil && iterator.candidateEquality.equal,
			reservation,
			iterator.retainedReservation,
			reservation.Context(),
			firstContext,
			reservation.Bytes(),
			firstContext.BytesConsumed(),
			firstContextCharge,
			tooSmall.BytesConsumed(),
		)
	}

	result, ok, err := groupIterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want one grouped row", ok, err)
	}
	key, found := result.Field("key")
	if !found || key.Kind() != KindTable {
		t.Fatalf("group key=%v found=%t, want nested table", key, found)
	}
	if leftFactoryCalls != 1 || rightFactoryCalls != 1 {
		t.Fatalf("nested iterator factories left=%d right=%d, want exactly one each", leftFactoryCalls, rightFactoryCalls)
	}
	if leftIterator.closeCalls != 1 || rightIterator.closeCalls != 1 {
		t.Fatalf("nested iterator Close calls left=%d right=%d, want exactly one each", leftIterator.closeCalls, rightIterator.closeCalls)
	}
	if _, ok, err := groupIterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("final Next=(ok=%t, err=%v), want EOF", ok, err)
	}
}

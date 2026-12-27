package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type groupCloseFailureIterator struct {
	closeErr error
	closeCalls int
}
func (it *groupCloseFailureIterator) Next(*EvaluationContext) (Value,bool,error) {
	return Value{},false,nil
}
func (it *groupCloseFailureIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// This fixture has no retained resources: its Close error is a completed
// diagnostic, not a request for the parent to keep the iterator alive.
func (it *groupCloseFailureIterator) tableIteratorCleanupPending() bool {
	return false
}

type groupSiblingRetryCloseIterator struct {
	calls                 int
	cause                 error
	closeAttemptedFromNext bool
}

func (it *groupSiblingRetryCloseIterator) tableIteratorCloseAttempted() bool {
	return it.closeAttemptedFromNext
}

func (it *groupSiblingRetryCloseIterator) tableIteratorClearCloseAttemptedFromNext() {
	it.closeAttemptedFromNext = false
}

func (it *groupSiblingRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupSiblingRetryCloseIterator) Close() error {
	it.calls++
	if it.calls == 1 {
		return it.cause
	}
	return nil
}

func (it *groupSiblingRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls == 1
}

// P10-3811 ensures LocalGroup's first caller Close clears stale descendant
// Next-close provenance when LocalGroup itself already attempted EOF cleanup.
func TestLocalGroupExplicitRetryClearsDescendantNextCloseMarker(t *testing.T) {
	cleanupErr := errors.New("descendant source cleanup pending")
	source := &groupSiblingRetryCloseIterator{
		calls:                  1,
		cause:                  cleanupErr,
		closeAttemptedFromNext: true,
	}
	iterator := &localGroupStreamingIterator{
		inner:                 source,
		closed:                true,
		closeAttemptedFromNext: true,
		pendingChildErr:       cleanupErr,
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful descendant cleanup", err)
	}
	if source.calls != 2 {
		t.Fatalf("source Close calls=%d, want 2 after one explicit retry", source.calls)
	}
	if source.closeAttemptedFromNext {
		t.Fatal("explicit LocalGroup retry left descendant Next-close marker set")
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful explicit retry retained descendant cleanup ownership")
	}
}

func TestLocalGroupDoesNotPromoteEqualityOnlyRetryToReservationHistory(t *testing.T) {
	equalityFailure := errors.New("Equality-only cleanup remains pending")
	equalityRetry := &retryableEqualityCloseIterator{closeErr: equalityFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{rightTableIterator: equalityRetry}},
	}
	reservationContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(reservationContext)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("reserve LocalGroup checkpoint bytes: %v", err)
	}
	if !reservationContext.releaseBytes(24) {
		t.Fatal("failed to inject retained reservation ledger deficit")
	}
	iterator := &localGroupStreamingIterator{
		candidateEquality:   state,
		resourceContext:     reservationContext,
		retainedReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, equalityFailure) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want Equality and reservation cleanup diagnostics", firstErr)
	}
	if iterator.candidateEquality != state || iterator.retainedReservation != reservation {
		t.Fatal("first Close lost retryable Equality or reservation ownership")
	}
	if iterator.reservationRecoveryDiagnosticRequired {
		t.Fatal("Equality-only retry incorrectly retained source-coupled reservation recovery classification")
	}
	if err := reservationContext.consumeBytes(24); err != nil {
		t.Fatalf("restore reservation ledger before retry: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want successful Equality and reservation recovery without historical promotion", err)
	}
	if iterator.candidateEquality != nil || iterator.retainedReservation != nil ||
		reservation.Bytes() != 0 || reservationContext.BytesConsumed() != 0 {
		t.Fatal("successful retry retained Equality or reservation ownership")
	}
	if equalityRetry.calls != 2 {
		t.Fatalf("Equality Close calls=%d, want 2", equalityRetry.calls)
	}
	if recovered := iterator.tableIteratorRecoveredCloseDiagnostic(); recovered != nil {
		t.Fatalf("recovered diagnostic=%v, want nil for Equality-only retry", recovered)
	}
	// Equality-only recovery must stay out of generic close history, but the
	// reservation-specific hook must retain the refund provenance so a parent
	// can remove only that recovered component from an aggregate cached earlier.
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("reservation recovery diagnostic=%v, want retained-resource refund history", recovered)
	}
}

func TestLocalGroupPreservesCompletedEqualityDiagnosticWhileSourceRetries(t *testing.T) {
	completedFailure := errors.New("nested equality cleanup completed with diagnostic")
	equalityRetryFailure := errors.New("nested equality sibling cleanup pending")
	sourceFailure := errors.New("Group source cleanup pending")
	completed := &completedDiagnosticEqualityCloseIterator{closeErr: completedFailure}
	equalityRetry := &retryableEqualityCloseIterator{closeErr: equalityRetryFailure}
	source := &groupSiblingRetryCloseIterator{cause: sourceFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{
			leftTableIterator: completed,
			rightTableIterator: equalityRetry,
		}},
	}
	reservationContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(reservationContext)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("reserve LocalGroup checkpoint bytes: %v", err)
	}
	// Damage only the aggregate ledger, leaving the reservation token intact,
	// so Close must retain the token for a later refund retry.
	if !reservationContext.releaseBytes(24) {
		t.Fatal("failed to inject retained reservation ledger deficit")
	}
	iterator := &localGroupStreamingIterator{
		inputColumns: []TableColumn{{Name: "region", TypeName: "text"}},
		keys: []string{"region"},
		aggregations: []TableAggregation{{Name: "count"}},
		active: true,
		activeKeys: []Value{TextValue("North")},
		activeRows: []Value{TextValue("retained row")},
		candidate: TextValue("lookahead"),
		hasCandidate: true,
		candidateKeys: []Value{TextValue("South")},
		candidateKeysReady: true,
		candidateEquality: state,
		inner: source,
		stats: newTableExecutionStats(),
		nodeID: "local-group-nested-cleanup",
		resourceContext: reservationContext,
		retainedReservation: reservation,
	}

	firstErr := iterator.Close()
	for _, cause := range []error{completedFailure, equalityRetryFailure, sourceFailure} {
		if !errors.Is(firstErr, cause) {
			t.Errorf("first Close error %v does not contain %v", firstErr, cause)
		}
	}
	if iterator.candidateEquality != state || iterator.inner != source {
		t.Fatal("first Close discarded nested Equality or source cleanup ownership")
	}
	if iterator.inputColumns != nil || iterator.keys != nil || iterator.aggregations != nil ||
		iterator.active || iterator.activeKeys != nil || iterator.activeRows != nil ||
		iterator.candidate.IsValid() || iterator.hasCandidate || iterator.candidateKeys != nil ||
		iterator.candidateKeysReady || iterator.stats != nil || iterator.nodeID != "" {
		t.Fatal("first Close retained LocalGroup plan or row-checkpoint references while nested cleanup was pending")
	}
	if iterator.retainedReservation != reservation || reservation.Bytes() != 24 || reservationContext.BytesConsumed() != 0 {
		t.Fatalf("first Close lost retryable byte reservation: token=%v owned=%d ledger=%d",
			iterator.retainedReservation, reservation.Bytes(), reservationContext.BytesConsumed())
	}
	if !iterator.reservationRecoveryDiagnosticRequired {
		t.Fatal("first Close did not retain reservation recovery classification alongside pending source ownership")
	}
	if !iterator.reservationSourceCloseHistoryRequired || !errors.Is(iterator.reservationReleaseHistoryErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close lost source-coupled refund history: required=%t history=%v",
			iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseHistoryErr)
	}
	if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close error=%v, want retained reservation cleanup diagnostic", firstErr)
	}
	if err := reservationContext.consumeBytes(24); err != nil {
		t.Fatalf("restore reservation ledger before retry: %v", err)
	}
	if completed.calls != 1 || equalityRetry.calls != 1 || source.calls != 1 {
		t.Fatalf("first Close calls: completed=%d equalityRetry=%d source=%d, want 1/1/1",
			completed.calls, equalityRetry.calls, source.calls)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, completedFailure) || !errors.Is(secondErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("retry Close error=%v, want preserved Equality and reservation diagnostics (sourceHistoryRequired=%t reservationHistory=%v retainedReservation=%p innerAttached=%t equalityAttached=%t closeErr=%v pendingChildErr=%v recoveredReservation=%v)",
			secondErr, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseHistoryErr,
			iterator.retainedReservation, iterator.inner != nil, iterator.candidateEquality != nil,
			iterator.closeErr, iterator.pendingChildErr, iterator.recoveredReservationReleaseDiagnostic())
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 || reservationContext.BytesConsumed() != 0 {
		t.Fatalf("successful retry retained byte reservation: token=%v owned=%d ledger=%d",
			iterator.retainedReservation, reservation.Bytes(), reservationContext.BytesConsumed())
	}
	if errors.Is(secondErr, equalityRetryFailure) || errors.Is(secondErr, sourceFailure) {
		t.Fatalf("retry Close replayed resolved attempt errors: %v", secondErr)
	}
	recoveredDiagnostic := iterator.tableIteratorRecoveredCloseDiagnostic()
	if !errors.Is(recoveredDiagnostic, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered child diagnostic=%v, want stable reservation cleanup category", recoveredDiagnostic)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil {
		t.Fatal("successful retry retained nested cleanup ownership")
	}
	if completed.calls != 1 || equalityRetry.calls != 2 || source.calls != 2 {
		t.Fatalf("retry Close calls: completed=%d equalityRetry=%d source=%d, want 1/2/2",
			completed.calls, equalityRetry.calls, source.calls)
	}
	if err := iterator.Close(); !errors.Is(err, completedFailure) || !errors.Is(err, ErrTableRetainedResourceCleanup) {
		t.Fatalf("idempotent Close=%v, want historical Equality and reservation diagnostics (completedEquality=%t sourceHistoryRequired=%t reservationHistory=%v recoveredReservation=%v closeErr=%v pendingChildErr=%v)",
			err, iterator.completedEqualityCloseDiagnostic, iterator.reservationSourceCloseHistoryRequired,
			iterator.reservationReleaseHistoryErr, iterator.recoveredReservationReleaseDiagnostic(),
			iterator.closeErr, iterator.pendingChildErr)
	}
	if completed.calls != 1 || equalityRetry.calls != 2 || source.calls != 2 {
		t.Fatal("idempotent Close replayed completed cleanup")
	}
}

func TestGroupLazyReplaysExplicitInnerCloseFailureOnNext(t *testing.T) {
	closeErr:=errors.New("group output close failure")
	inner:=&groupCloseFailureIterator{closeErr:closeErr}
	iterator:=&groupLazyIterator{
		inner:inner,
		initialized:true,
		source:&Table{},
		keys:[]string{"key"},
		aggregations:[]TableAggregation{{Name:"count"}},
	}
	if err:=iterator.Close(); !errors.Is(err,closeErr) {
		t.Fatalf("Close() = %v, want inner close failure",err)
	}
	for i:=0;i<2;i++ {
		_,ok,err:=iterator.Next(NewEvaluationContext())
		if ok||!errors.Is(err,closeErr) {
			t.Fatalf("Next #%d = (ok=%v, err=%v), want replayed close failure",i+1,ok,err)
		}
	}
	if inner.closeCalls!=1 { t.Fatalf("inner Close calls=%d, want 1",inner.closeCalls) }
	if iterator.inner!=nil||iterator.source!=nil||iterator.keys!=nil||iterator.aggregations!=nil {
		t.Fatalf("GroupLazy retained references after Close: inner=%t source=%t keys=%t aggregations=%t pending=%t closeErr=%v pendingChildErr=%v",
			iterator.inner!=nil, iterator.source!=nil, iterator.keys!=nil, iterator.aggregations!=nil,
			iterator.tableIteratorCleanupPending(), iterator.closeErr, iterator.pendingChildErr)
	}
}

func TestGroupLazyExplicitCloseBeforeInitializationReleasesPlanReferences(t *testing.T) {
	source := &Table{columns: []TableColumn{{Name: "key"}}}
	aggregation := TableAggregation{
		Name: "count",
		InputColumns: []string{"value"},
	}
	comparer := TextValue("retained comparer sentinel")
	iterator := &groupLazyIterator{
		source: source,
		keys: []string{"key"},
		aggregations: []TableAggregation{aggregation},
		kind: GroupKindGlobal,
		comparer: comparer,
		stats: &TableExecutionStats{},
		nodeID: "group-lazy-close-before-init",
	}

	if iterator.initialized {
		t.Fatal("test iterator unexpectedly initialized")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close before initialization = %v", err)
	}
	if !iterator.closed || iterator.source != nil || iterator.keys != nil ||
		iterator.aggregations != nil || iterator.comparer.Kind() != KindInvalid ||
		iterator.stats != nil || iterator.nodeID != "" || iterator.inner != nil {
		t.Fatal("Close before initialization retained GroupLazy plan references")
	}
	_, ok, firstNextErr := iterator.Next(NewEvaluationContext())
	if ok || firstNextErr == nil {
		t.Fatalf("Next after pre-initialization Close = (ok=%t, err=%v), want closed error", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(NewEvaluationContext())
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated Next after pre-initialization Close = (ok=%t, err=%v), want stable cached error identity %v", ok, repeatedNextErr, firstNextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close = %v, want idempotent success", err)
	}
}

func TestGroupIteratorsRetryPendingChildCleanupWithoutStaleErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "lazy group",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &groupLazyIterator{inner: inner}
			},
		},
		{
			name: "local streaming group",
			wrap: func(inner TableRowIterator) TableRowIterator {
				return &localGroupStreamingIterator{inner: inner}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanupErr := errors.New("group child cleanup pending")
			source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
			iterator := tc.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("first Close() = %v, want child cleanup error", err)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("Group iterator lost child ownership while cleanup was pending")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close() = %v, want successful retry without stale error", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("Group iterator retained child ownership after successful cleanup")
			}
			if source.calls != 2 {
				t.Fatalf("source Close calls = %d, want exactly 2", source.calls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("idempotent Close() = %v, want nil", err)
			}
			if source.calls != 2 {
				t.Fatalf("repeated Close replayed child cleanup: calls=%d", source.calls)
			}
		})
	}
}

func TestGroupDistinctNestedCleanupRetriesAcrossOwnershipLayers(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "lazy group over distinct",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &groupLazyIterator{inner: &distinctTableIterator{inner: source}}
			},
		},
		{
			name: "streaming group over distinct",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &localGroupStreamingIterator{inner: &distinctTableIterator{inner: source}}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanupErr := errors.New("deep Group-Distinct cleanup pending")
			source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
			iterator := tc.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("first Close() = %v, want nested cleanup error", err)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("outer Group dropped nested Distinct ownership before source cleanup")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("retry Close() = %v, want complete nested cleanup", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("outer Group retained nested ownership after successful cleanup")
			}
			if source.calls != 2 {
				t.Fatalf("source Close calls = %d, want 2", source.calls)
			}
		})
	}
}


func TestGroupFilterDistinctNestedCleanupRetriesAcrossOwnershipLayers(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "lazy group through filter and distinct",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &groupLazyIterator{
					inner: &filterTableIterator{
						inner: &distinctTableIterator{inner: source},
					},
				}
			},
		},
		{
			name: "streaming group through filter and distinct",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &localGroupStreamingIterator{
					inner: &filterTableIterator{
						inner: &distinctTableIterator{inner: source},
					},
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanupErr := errors.New("deep Group-Filter-Distinct cleanup pending")
			source := &wrapperRetryCloseIterator{failures: 1, cause: cleanupErr}
			iterator := tc.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			if err := iterator.Close(); !errors.Is(err, cleanupErr) {
				t.Fatalf("first Close() = %v, want nested cleanup error", err)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("outer Group dropped nested cleanup ownership")
			}
			if source.calls != 1 {
				t.Fatalf("source Close calls after first attempt = %d, want 1", source.calls)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("retry Close() = %v, want successful cleanup", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("outer Group retained nested ownership after successful cleanup")
			}
			if source.calls != 2 {
				t.Fatalf("source Close calls after retry = %d, want 2", source.calls)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("terminal Close() = %v, want idempotent success", err)
			}
			if source.calls != 2 {
				t.Fatalf("terminal Close retried completed cleanup: calls = %d, want 2", source.calls)
			}
		})
	}
}


func TestGroupFilterDistinctNestedCleanupSurvivesRepeatedFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "lazy group",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &groupLazyIterator{inner: &filterTableIterator{
					inner: &distinctTableIterator{inner: source},
				}}
			},
		},
		{
			name: "streaming group",
			wrap: func(source TableRowIterator) TableRowIterator {
				return &localGroupStreamingIterator{inner: &filterTableIterator{
					inner: &distinctTableIterator{inner: source},
				}}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanupErr := errors.New("nested cleanup remains pending")
			source := &wrapperRetryCloseIterator{failures: 2, cause: cleanupErr}
			iterator := tc.wrap(source)
			state := iterator.(tableIteratorCleanupState)

			for attempt := 1; attempt <= 2; attempt++ {
				err := iterator.Close()
				if !errors.Is(err, cleanupErr) {
					t.Fatalf("Close attempt %d = %v, want nested cleanup error", attempt, err)
				}
				if !state.tableIteratorCleanupPending() {
					t.Fatalf("cleanup ownership lost after failed attempt %d", attempt)
				}
				if source.calls != attempt {
					t.Fatalf("source Close calls after attempt %d = %d", attempt, source.calls)
				}
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("third Close() = %v, want successful recovery without stale error", err)
			}
			if state.tableIteratorCleanupPending() {
				t.Fatal("cleanup ownership remains after successful recovery")
			}
			if source.calls != 3 {
				t.Fatalf("source Close calls after recovery = %d, want 3", source.calls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("terminal Close() = %v, want idempotent success", err)
			}
			if source.calls != 3 {
				t.Fatalf("terminal Close repeated completed cleanup: calls=%d", source.calls)
			}
		})
	}
}


func TestLocalGroupClosedNextPrioritizesPendingCleanupOverCancellation(t *testing.T) {
	cleanupErr := errors.New("local Group child cleanup pending")
	child := &groupLazyRetryableCloseIterator{pending: true, firstErr: cleanupErr}
	iterator := &localGroupStreamingIterator{inner: child}
	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close() = %v, want pending child cleanup", err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	_, ok, firstErr := iterator.Next(ctx)
	if ok || !errors.Is(firstErr, cleanupErr) || errors.Is(firstErr, context.Canceled) {
		t.Fatalf("closed Next() = (ok=%v, err=%v), want cleanup diagnostic before cancellation", ok, firstErr)
	}
	_, ok, repeatedErr := iterator.Next(ctx)
	if ok || repeatedErr != firstErr {
		t.Fatalf("repeated closed Next error = %v, want stable cached identity %v", repeatedErr, firstErr)
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls from closed Next = %d, want 1", child.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful cleanup", err)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("local Group retained child ownership after successful cleanup")
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls after retry = %d, want 2", child.closeCalls)
	}
}

func TestLocalGroupCleanClosedNextObservesCancellation(t *testing.T) {
	iterator := &localGroupStreamingIterator{}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() = %v, want clean close", err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
	if ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("clean closed Next() = (ok=%v, err=%v), want caller cancellation", ok, err)
	}
}


// GroupLazy releases its materialized-plan references on the first Close,
// even when its output iterator still owns retryable cleanup. The child remains
// reachable for Close retry, while closed Next keeps the original diagnostic.
func TestGroupLazyCloseReleasesPlanWhileRetainingRetryableChild(t *testing.T) {
	cleanupErr := errors.New("GroupLazy output cleanup pending")
	child := &groupSiblingRetryCloseIterator{cause: cleanupErr}
	iterator := &groupLazyIterator{
		source:       &Table{columns: []TableColumn{{Name: "key"}}},
		keys:         []string{"key"},
		aggregations: []TableAggregation{{Name: "count"}},
		kind:         GroupKindGlobal,
		comparer:     TextValue("retained comparer"),
		stats:        &TableExecutionStats{},
		nodeID:       "group-lazy-retry-close",
		inner:        child,
	}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close() = %v, want child cleanup diagnostic", err)
	}
	if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatal("GroupLazy dropped child ownership after retryable cleanup failure")
	}
	if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
		iterator.comparer.Kind() != KindInvalid || iterator.stats != nil ||
		iterator.nodeID != "" || iterator.kind != 0 {
		t.Fatal("GroupLazy retained plan references while child cleanup was pending")
	}

	_, ok, nextErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, cleanupErr) {
		t.Fatalf("closed Next() = (ok=%t, err=%v), want original cleanup diagnostic", ok, nextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry = %v, want successful child cleanup", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("GroupLazy retained child ownership after successful retry")
	}
	if child.calls != 2 {
		t.Fatalf("child Close calls = %d, want initial attempt and one retry", child.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close() = %v, want idempotent success", err)
	}
	if child.calls != 2 {
		t.Fatalf("terminal Close replayed child cleanup: calls=%d", child.calls)
	}
}


func TestGroupLazyReleasesPlanAcrossRepeatedChildCleanupFailures(t *testing.T) {
	cleanupErr := errors.New("GroupLazy child cleanup still pending")
	child := &p1985RetryingCloseIterator{failures: 2, cause: cleanupErr}
	iterator := &groupLazyIterator{
		source:       &Table{columns: []TableColumn{{Name: "key"}}},
		keys:         []string{"key"},
		aggregations: []TableAggregation{{Name: "count"}},
		kind:         GroupKindGlobal,
		comparer:     TextValue("repeated retry comparer"),
		stats:        &TableExecutionStats{},
		nodeID:       "group-lazy-repeated-retry",
		inner:        child,
	}

	for attempt := 1; attempt <= 2; attempt++ {
		err := iterator.Close()
		if !errors.Is(err, cleanupErr) {
			t.Fatalf("Close attempt %d = %v, want pending child cleanup diagnostic", attempt, err)
		}
		if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
			t.Fatalf("GroupLazy lost child cleanup ownership after attempt %d", attempt)
		}
		if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil ||
			iterator.comparer.Kind() != KindInvalid || iterator.stats != nil ||
			iterator.nodeID != "" || iterator.kind != 0 {
			t.Fatalf("GroupLazy retained plan references after cleanup attempt %d", attempt)
		}
		if child.calls != attempt {
			t.Fatalf("child Close calls after attempt %d = %d, want %d", attempt, child.calls, attempt)
		}
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close() = %v, want successful cleanup", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("GroupLazy retained child ownership after successful third attempt")
	}
	if child.calls != 3 {
		t.Fatalf("child Close calls after recovery = %d, want 3", child.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("terminal Close() = %v, want idempotent success", err)
	}
	if child.calls != 3 {
		t.Fatalf("terminal Close replayed completed child cleanup: calls=%d", child.calls)
	}
}

func TestLocalGroupClosedNextPreservesReservationAndPendingChildDiagnostics(t *testing.T) {
	childFailure := errors.New("LocalGroup child cleanup still pending after close")
	reservationContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(reservationContext)
	if err := reservation.Reserve(32); err != nil {
		t.Fatalf("reserve retained checkpoint: %v", err)
	}
	if !reservationContext.releaseBytes(32) {
		t.Fatal("failed to inject retained reservation ledger deficit")
	}
	child := &groupSiblingRetryCloseIterator{cause: childFailure}
	iterator := &localGroupStreamingIterator{
		inner: child,
		resourceContext: reservationContext,
		retainedReservation: reservation,
	}

	firstCloseErr := iterator.Close()
	if !errors.Is(firstCloseErr, childFailure) || !errors.Is(firstCloseErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close() = %v, want child and reservation diagnostics", firstCloseErr)
	}
	if iterator.inner != child || iterator.retainedReservation != reservation {
		t.Fatal("failed Close lost pending child or reservation ownership")
	}
	if !iterator.reservationSourceCloseHistoryRequired ||
		!errors.Is(iterator.reservationReleaseHistoryErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close did not classify refund as source-coupled history: required=%t history=%v",
			iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseHistoryErr)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	closedContext := NewEvaluationContextWithContext(host)
	_, ok, closedNextErr := iterator.Next(closedContext)
	if ok || !errors.Is(closedNextErr, childFailure) ||
		!errors.Is(closedNextErr, ErrTableRetainedResourceCleanup) ||
		errors.Is(closedNextErr, context.Canceled) {
		t.Fatalf("closed Next() = (ok=%t, err=%v), want both cleanup diagnostics before cancellation", ok, closedNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(closedContext)
	if ok || repeatedNextErr != closedNextErr {
		t.Fatalf("repeated closed Next() = (ok=%t, err=%v), want stable cached error identity %v", ok, repeatedNextErr, closedNextErr)
	}
	if child.calls != 1 {
		t.Fatalf("closed Next retried child cleanup: calls=%d, want 1", child.calls)
	}

	if err := reservationContext.consumeBytes(32); err != nil {
		t.Fatalf("restore reservation ledger: %v", err)
	}
	retryCloseErr := iterator.Close()
	if !errors.Is(retryCloseErr, ErrTableRetainedResourceCleanup) || errors.Is(retryCloseErr, childFailure) {
		t.Fatalf("retry Close() = %v, want historical refund diagnostic without resolved child failure (sourceHistoryRequired=%t reservationHistory=%v retainedReservation=%p innerAttached=%t closeErr=%v pendingChildErr=%v recoveredReservation=%v)",
			retryCloseErr, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseHistoryErr,
			iterator.retainedReservation, iterator.inner != nil, iterator.closeErr, iterator.pendingChildErr,
			iterator.recoveredReservationReleaseDiagnostic())
	}
	if iterator.inner != nil || iterator.retainedReservation != nil ||
		reservation.Bytes() != 0 || reservationContext.BytesConsumed() != 0 {
		t.Fatal("retry Close did not release both child and retained reservation")
	}
	if child.calls != 2 {
		t.Fatalf("child Close calls after retry=%d, want 2", child.calls)
	}
}

func TestLocalGroupClosedNextPreservesNestedEqualityAndSourceDiagnostics(t *testing.T) {
	completedFailure := errors.New("nested Equality cleanup completed with diagnostic")
	equalityRetryFailure := errors.New("nested Equality cleanup still pending")
	sourceFailure := errors.New("LocalGroup source cleanup still pending")
	completed := &completedDiagnosticEqualityCloseIterator{closeErr: completedFailure}
	equalityRetry := &retryableEqualityCloseIterator{closeErr: equalityRetryFailure}
	source := &groupSiblingRetryCloseIterator{cause: sourceFailure}
	state := &valueEqualityState{
		pending: []valueEqualityPair{{
			leftTableIterator: completed,
			rightTableIterator: equalityRetry,
		}},
	}
	iterator := &localGroupStreamingIterator{
		candidateEquality: state,
		inner: source,
	}

	firstCloseErr := iterator.Close()
	for _, cause := range []error{completedFailure, equalityRetryFailure, sourceFailure} {
		if !errors.Is(firstCloseErr, cause) {
			t.Fatalf("first Close() = %v, want diagnostic %v", firstCloseErr, cause)
		}
	}
	if iterator.candidateEquality != state || iterator.inner != source {
		t.Fatal("first Close lost nested Equality or source cleanup ownership")
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	closedContext := NewEvaluationContextWithContext(host)
	_, ok, firstNextErr := iterator.Next(closedContext)
	for _, cause := range []error{completedFailure, equalityRetryFailure, sourceFailure} {
		if ok || !errors.Is(firstNextErr, cause) {
			t.Fatalf("closed Next() = (ok=%t, err=%v), want diagnostic %v", ok, firstNextErr, cause)
		}
	}
	if errors.Is(firstNextErr, context.Canceled) {
		t.Fatalf("closed Next() = %v, want cleanup diagnostics before cancellation", firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(closedContext)
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next() = (ok=%t, err=%v), want stable cached error identity %v",
			ok, repeatedNextErr, firstNextErr)
	}
	if completed.calls != 1 || equalityRetry.calls != 1 || source.calls != 1 {
		t.Fatalf("closed Next retried cleanup: completed=%d equality=%d source=%d, want 1/1/1",
			completed.calls, equalityRetry.calls, source.calls)
	}

	retryCloseErr := iterator.Close()
	if !errors.Is(retryCloseErr, completedFailure) ||
		errors.Is(retryCloseErr, equalityRetryFailure) || errors.Is(retryCloseErr, sourceFailure) {
		t.Fatalf("retry Close() = %v, want only historical completed Equality diagnostic", retryCloseErr)
	}
	if iterator.candidateEquality != nil || iterator.inner != nil {
		t.Fatal("successful retry retained nested Equality or source ownership")
	}
	if completed.calls != 1 || equalityRetry.calls != 2 || source.calls != 2 {
		t.Fatalf("retry Close calls: completed=%d equality=%d source=%d, want 1/2/2",
			completed.calls, equalityRetry.calls, source.calls)
	}
}




type groupRepeatedCloseFailureIterator struct {
	calls       int
	failures    int
	cause       error
}

func (it *groupRepeatedCloseFailureIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupRepeatedCloseFailureIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return it.cause
	}
	return nil
}

func (it *groupRepeatedCloseFailureIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

// P10-3881 keeps source-coupled refund history visible only until the source
// owner completes its independent cleanup retries.
func TestLocalGroupRecoveredRefundRemainsDiagnosticUntilSourceCleanupCompletes(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("reserve retained checkpoint: %v", err)
	}
	if !ctx.releaseBytes(24) {
		t.Fatal("failed to inject retained reservation refund fault")
	}
	sourceErr := errors.New("LocalGroup source cleanup remains pending")
	source := &groupRepeatedCloseFailureIterator{failures: 2, cause: sourceErr}
	iterator := &localGroupStreamingIterator{
		inner: source,
		resourceContext: ctx,
		retainedReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, sourceErr) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want source and reservation cleanup failures", firstErr)
	}
	if iterator.inner != source || iterator.retainedReservation != reservation {
		t.Fatal("first Close lost independently retryable cleanup owners")
	}
	if !iterator.reservationSourceCloseHistoryRequired || iterator.reservationReleaseHistoryErr == nil {
		t.Fatalf("first Close did not classify the overlapping source/refund failure: sourceHistoryRequired=%t history=%v sourceAttached=%t pendingChildErr=%v",
			iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseHistoryErr,
			iterator.inner != nil, iterator.pendingChildErr)
	}
	if err := ctx.consumeBytes(24); err != nil {
		t.Fatalf("restore reservation ledger: %v", err)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, sourceErr) || !errors.Is(secondErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("second Close=%v, want current source failure and source-coupled refund history (sourceHistoryRequired=%t sourceAttached=%t retainedReservation=%p history=%v pendingChildErr=%v closeErr=%v)",
			secondErr, iterator.reservationSourceCloseHistoryRequired, iterator.inner != nil,
			iterator.retainedReservation, iterator.reservationReleaseHistoryErr, iterator.pendingChildErr, iterator.closeErr)
	}
	if iterator.inner != source || iterator.retainedReservation != nil || reservation.Bytes() != 0 {
		t.Fatal("second Close did not independently recover the reservation while retaining source ownership")
	}
	if !iterator.reservationSourceCloseHistoryRequired {
		t.Fatal("source-coupled refund history was cleared while source cleanup remains pending")
	}
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("parent recovery diagnostic=%v, want retained refund history while source remains attached", recovered)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close=%v, want success after source cleanup completes without replaying recovered refund (sourceHistoryRequired=%t reservationErr=%v terminalReservationErr=%v reservationHistory=%v closeErr=%v pendingChildErr=%v terminalErr=%v innerAttached=%t)",
			err, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseErr, iterator.terminalReservationErr,
			iterator.reservationReleaseHistoryErr, iterator.closeErr, iterator.pendingChildErr, iterator.terminalErr, iterator.inner != nil)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() || source.calls != 3 {
		t.Fatalf("final cleanup state: source=%p pending=%t calls=%d, want nil/false/3",
			iterator.inner, iterator.tableIteratorCleanupPending(), source.calls)
	}
	if iterator.reservationSourceCloseHistoryRequired || iterator.reservationRecoveryDiagnosticRequired {
		t.Fatalf("source-coupled direct-Close classification survived source detach: sourceHistoryRequired=%t recoveryRequired=%t",
			iterator.reservationSourceCloseHistoryRequired, iterator.reservationRecoveryDiagnosticRequired)
	}
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("final parent recovery diagnostic=%v, want durable refund history after source detach", recovered)
	}
}

// P10-2449 verifies that LocalGroup EOF keeps a retryable source cleanup
// owner attached until an explicit Close retry completes it.
func TestLocalGroupEOFPreservesRetryableSourceCleanup(t *testing.T) {
	cleanupErr := errors.New("LocalGroup EOF source cleanup pending")
	source := &groupSiblingRetryCloseIterator{cause: cleanupErr}
	iterator := &localGroupStreamingIterator{
		inner: source,
		done: true,
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, cleanupErr) {
		t.Fatalf("first EOF Next=(ok=%t, err=%v), want pending source cleanup", ok, firstErr)
	}
	if !iterator.closed || iterator.inner != source || !iterator.tableIteratorCleanupPending() {
		t.Fatal("LocalGroup EOF lost its pending source cleanup owner")
	}
	if source.calls != 1 {
		t.Fatalf("source Close calls after EOF=%d, want 1", source.calls)
	}

	_, ok, repeatedErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(repeatedErr, cleanupErr) {
		t.Fatalf("repeated EOF Next=(ok=%t, err=%v), want pending cleanup diagnostic", ok, repeatedErr)
	}
	if source.calls != 1 {
		t.Fatalf("repeated Next retried source cleanup: calls=%d, want 1", source.calls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful source cleanup", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful source cleanup retry retained ownership")
	}
	if source.calls != 2 {
		t.Fatalf("source Close calls after retry=%d, want 2", source.calls)
	}

	_, ok, finalErr := iterator.Next(NewEvaluationContext())
	if ok || finalErr != nil {
		t.Fatalf("Next after cleanup retry=(ok=%t, err=%v), want clean EOF", ok, finalErr)
	}
}


// P10-2450 protects the final LocalGroup row when releasing its retained
// checkpoint fails: the row is published once and Close can later retry.
func TestLocalGroupFinalRowSurvivesReservationReleaseRetry(t *testing.T) {
	owner := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(128); err != nil {
		t.Fatalf("reserve group checkpoint: %v", err)
	}
	if !owner.releaseBytes(128) {
		t.Fatal("failed to inject retained reservation refund fault")
	}
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("North")})
	iterator := &localGroupStreamingIterator{
		inputColumns: []TableColumn{{Name: "key", TypeName: "text"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{TextValue("North")},
		activeRows: []Value{row},
		sourceDone: true,
		retainedReservation: reservation,
		resourceContext: owner,
	}

	result, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("final group Next=(ok=%t, err=%v), want published final row", ok, nextErr)
	}
	key, found := result.Field("key")
	if !found || key.String() != `"North"` {
		t.Fatalf("final group key=%v found=%t, want North", key, found)
	}
	if !iterator.closed || iterator.retainedReservation != reservation ||
		!iterator.tableIteratorCleanupPending() {
		t.Fatal("final row cleanup failure lost retained reservation ownership")
	}

	_, ok, closedErr := iterator.Next(NewEvaluationContext())
	if ok || closedErr == nil || !errors.Is(closedErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("Next after final row=(ok=%t, err=%v), want retained cleanup diagnostic", ok, closedErr)
	}

	if err := owner.consumeBytes(128); err != nil {
		t.Fatalf("restore reservation accounting: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v, want successful cleanup without replaying recovered refund", err)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 || owner.BytesConsumed() != 0 {
		t.Fatal("Close retry did not release final group reservation")
	}
	if recovered := iterator.tableIteratorRecoveredCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("recovered diagnostic=%v, want parent-visible reservation recovery history", recovered)
	}
	_, ok, finalErr := iterator.Next(NewEvaluationContext())
	if ok || finalErr != nil {
		t.Fatalf("terminal Next=(ok=%t, err=%v), want clean EOF after recovered reservation cleanup", ok, finalErr)
	}
}


// P10-2452 combines final-group checkpoint refund failure with a retryable
// source Close failure. The completed row must escape before either cleanup
// obligation is reported, and a later Close must recover both owners.
func TestLocalGroupFinalRowSurvivesConcurrentSourceAndReservationCleanupFailures(t *testing.T) {
	owner := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(owner)
	if err := reservation.Reserve(96); err != nil {
		t.Fatalf("reserve group checkpoint: %v", err)
	}
	if !owner.releaseBytes(96) {
		t.Fatal("failed to inject retained reservation refund fault")
	}
	sourceFailure := errors.New("final LocalGroup source Close pending")
	source := &groupSiblingRetryCloseIterator{cause: sourceFailure}
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("West")})
	iterator := &localGroupStreamingIterator{
		inputColumns: []TableColumn{{Name: "key", TypeName: "text"}},
		keys: []string{"key"},
		active: true,
		activeKeys: []Value{TextValue("West")},
		activeRows: []Value{row},
		sourceDone: true,
		inner: source,
		retainedReservation: reservation,
		resourceContext: owner,
	}

	type releaseAttemptState struct {
		observation retainedByteReservationReleaseObservation
		closed bool
		closeCallFromNext bool
		closeAttemptedFromNext bool
		terminalReservationErrFromGroupCompletion bool
	}
	var releaseObservationsMu sync.Mutex
	var releaseObservations []releaseAttemptState
	releaseObservationsSnapshot := func() []releaseAttemptState {
		releaseObservationsMu.Lock()
		defer releaseObservationsMu.Unlock()
		return append([]releaseAttemptState(nil), releaseObservations...)
	}
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		if observation.reservation == reservation {
			releaseObservationsMu.Lock()
			releaseObservations = append(releaseObservations, releaseAttemptState{
				observation: observation,
				closed: iterator.closed,
				closeCallFromNext: iterator.reservationReleaseWasCloseCallFromNext,
				closeAttemptedFromNext: iterator.reservationReleaseWasNextClose,
				terminalReservationErrFromGroupCompletion: iterator.terminalReservationErrFromGroupCompletion,
			})
			releaseObservationsMu.Unlock()
		}
	})
	defer restoreReleaseObserver()

	result, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("final group Next=(ok=%t, err=%v), want completed row before cleanup diagnostics", ok, nextErr)
	}
	key, found := result.Field("key")
	if !found || key.String() != `"West"` {
		t.Fatalf("final group key=%v found=%t, want West", key, found)
	}
	if !iterator.closed || iterator.retainedReservation != reservation || iterator.inner != source ||
		!iterator.tableIteratorCleanupPending() {
		t.Fatal("final row publication lost one of the two pending cleanup owners")
	}
	if source.calls != 1 || reservation.Bytes() != 96 {
		t.Fatalf("first cleanup state: source Close calls=%d reservation bytes=%d, want 1/96", source.calls, reservation.Bytes())
	}
	firstReleaseAttempts := releaseObservationsSnapshot()
	if len(firstReleaseAttempts) != 1 || firstReleaseAttempts[0].observation.err == nil ||
		firstReleaseAttempts[0].observation.before != 0 || firstReleaseAttempts[0].observation.after != 0 {
		t.Fatalf("final-group Next performed duplicate reservation release attempts: %#v, want one failed attempt", firstReleaseAttempts)
	}

	_, ok, diagnostic := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(diagnostic, ErrTableRetainedResourceCleanup) || !errors.Is(diagnostic, sourceFailure) {
		t.Fatalf("closed Next=(ok=%t, err=%v), want both reservation and source diagnostics", ok, diagnostic)
	}
	if source.calls != 1 {
		t.Fatalf("closed Next retried source Close: calls=%d, want 1", source.calls)
	}

	if err := owner.consumeBytes(96); err != nil {
		t.Fatalf("repair reservation ledger: %v", err)
	}
	if reservation.Context() != owner || reservation.Bytes() != 96 || owner.BytesConsumed() != 96 {
		t.Fatalf("repaired reservation state: context=%p want=%p bytes=%d ledger=%d, want same owner and 96/96",
			reservation.Context(), owner, reservation.Bytes(), owner.BytesConsumed())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry=%v (reservation context=%p want=%p bytes=%d owner ledger=%d release attempts=%#v terminalReservationErr=%v reservationReleaseErr=%v reservationHistory=%v closeErr=%v pendingChildErr=%v terminalErr=%v sourceHistoryRequired=%t innerAttached=%t), want successful cleanup without replaying recovered refund",
			err, reservation.Context(), owner, reservation.Bytes(), owner.BytesConsumed(), releaseObservationsSnapshot(),
			iterator.terminalReservationErr, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr,
			iterator.closeErr, iterator.pendingChildErr, iterator.terminalErr, iterator.reservationSourceCloseHistoryRequired,
			iterator.inner != nil)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 || owner.BytesConsumed() != 0 {
		t.Fatal("Close retry did not release the recovered retained reservation")
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() || source.calls != 2 {
		t.Fatalf("source cleanup retry state: child=%p pending=%t calls=%d, want nil/false/2",
			iterator.inner, iterator.tableIteratorCleanupPending(), source.calls)
	}
	if iterator.reservationGroupCompletionHistoryRequired {
		t.Fatal("recovered final-group reservation still requires a pending-refund diagnostic")
	}
	_, ok, finalErr := iterator.Next(NewEvaluationContext())
	if ok || finalErr != nil {
		t.Fatalf("terminal Next=(ok=%t, err=%v), want clean EOF after both cleanup owners recover; reservation=%p tokenContext=%p tokenBytes=%d ownerBytes=%d terminalErr=%v terminalReservationErr=%v fromGroup=%t fromFinalGroup=%t releaseErr=%v releaseHistory=%v groupHistoryRequired=%t recoveryRequired=%t sourceHistoryRequired=%t releaseEverFailed=%t closedResultErr=%v innerAttached=%t pendingChildErr=%v closeErr=%v", ok, finalErr, iterator.retainedReservation, reservation.Context(), reservation.Bytes(), owner.BytesConsumed(), iterator.terminalErr, iterator.terminalReservationErr, iterator.terminalReservationErrFromGroupCompletion, iterator.terminalReservationErrFromFinalGroupCompletion, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr, iterator.reservationGroupCompletionHistoryRequired, iterator.reservationRecoveryDiagnosticRequired, iterator.reservationSourceCloseHistoryRequired, iterator.reservationReleaseEverFailed, iterator.closedResultErr, iterator.inner != nil, iterator.pendingChildErr, iterator.closeErr)
	}
}

func TestGroupLazySourceCloseRetryDiagnosticSurvivesClosedNextAndRefreshes(t *testing.T) {
	cleanupErr := errors.New("GroupLazy source iterator cleanup pending")
	source := &groupSiblingRetryCloseIterator{cause: cleanupErr}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	closedContext := NewEvaluationContextWithContext(host)
	iterator := &groupLazyIterator{
		source:         &Table{columns: []TableColumn{{Name: "key"}}},
		sourceIterator: source,
		keys:           []string{"key"},
		aggregations:   []TableAggregation{{Name: "count"}},
	}

	if err := iterator.Close(); !errors.Is(err, cleanupErr) {
		t.Fatalf("first Close() = %v, want source cleanup diagnostic", err)
	}
	if iterator.sourceIterator != source || !iterator.tableIteratorCleanupPending() {
		t.Fatal("GroupLazy lost source iterator ownership after failed Close")
	}
	_, ok, firstNextErr := iterator.Next(closedContext)
	if ok || !errors.Is(firstNextErr, cleanupErr) || errors.Is(firstNextErr, context.Canceled) {
		t.Fatalf("closed Next() = (ok=%v, err=%v), want source cleanup diagnostic before cancellation", ok, firstNextErr)
	}
	_, ok, repeatedNextErr := iterator.Next(closedContext)
	if ok || repeatedNextErr != firstNextErr {
		t.Fatalf("repeated closed Next() = (ok=%v, err=%v), want stable cached error %v", ok, repeatedNextErr, firstNextErr)
	}
	if source.calls != 1 {
		t.Fatalf("source Close calls from closed Next = %d, want 1", source.calls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("Close retry() = %v, want successful cleanup", err)
	}
	if iterator.sourceIterator != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("GroupLazy retained source iterator after successful Close retry")
	}
	if source.calls != 2 {
		t.Fatalf("source Close calls after retry = %d, want 2", source.calls)
	}
	_, ok, finalNextErr := iterator.Next(closedContext)
	if ok || !errors.Is(finalNextErr, context.Canceled) || errors.Is(finalNextErr, cleanupErr) {
		t.Fatalf("closed Next after successful retry = (ok=%v, err=%v), want caller cancellation without stale cleanup error", ok, finalNextErr)
	}
}

// A recovered refund from an explicit Close is replayed on the successful
// retry boundary once, then remains available only through parent diagnostics.
// A refund failure is not source-coupled when the source closes successfully
// in the same Close attempt. Repairing the refund must not replay it as a
// source-cleanup history diagnostic.
func TestLocalGroupDoesNotRetainSourceRefundHistoryAfterSourceCloseSucceeds(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(24); err != nil {
		t.Fatalf("reserve retained checkpoint: %v", err)
	}
	if !ctx.releaseBytes(24) {
		t.Fatal("failed to inject retained reservation refund fault")
	}
	source := &sliceTableIterator{}
	iterator := &localGroupStreamingIterator{
		inner: source,
		resourceContext: ctx,
		retainedReservation: reservation,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want reservation refund diagnostic", firstErr)
	}
	if iterator.inner != nil {
		t.Fatal("source cleanup did not complete during the first Close")
	}
	if iterator.reservationSourceCloseHistoryRequired || iterator.reservationRecoveryDiagnosticRequired ||
		iterator.reservationDirectCloseHistoryRequired {
		t.Fatal("successful source cleanup was incorrectly classified as durable direct/source-coupled refund history")
	}
	if err := ctx.consumeBytes(24); err != nil {
		t.Fatalf("restore reservation ledger: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want successful refund without source-history replay", err)
	}
	if iterator.retainedReservation != nil || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatal("successful refund retry retained reservation ownership")
	}
}

func TestLocalGroupExplicitCloseRefundRecoveryIsReportedOnce(t *testing.T) {
	cleanupErr := errors.New("LocalGroup child cleanup pending during refund recovery")
	child := &groupSiblingRetryCloseIterator{cause: cleanupErr}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(32); err != nil {
		t.Fatalf("reserve retained checkpoint: %v", err)
	}
	if !ctx.releaseBytes(32) {
		t.Fatal("failed to inject retained reservation refund fault")
	}
	iterator := &localGroupStreamingIterator{
		inner: child,
		resourceContext: ctx,
		retainedReservation: reservation,
	}

	type releaseAttemptState struct {
		observation retainedByteReservationReleaseObservation
		closed bool
		closeCallFromNext bool
		closeAttemptedFromNext bool
		terminalReservationErrFromGroupCompletion bool
	}
	var releaseObservationsMu sync.Mutex
	var releaseObservations []releaseAttemptState
	releaseObservationsSnapshot := func() []releaseAttemptState {
		releaseObservationsMu.Lock()
		defer releaseObservationsMu.Unlock()
		return append([]releaseAttemptState(nil), releaseObservations...)
	}
	restoreReleaseObserver := setRetainedByteReservationReleaseObserver(func(observation retainedByteReservationReleaseObservation) {
		if observation.reservation == reservation {
			releaseObservationsMu.Lock()
			releaseObservations = append(releaseObservations, releaseAttemptState{
				observation: observation,
				closed: iterator.closed,
				closeCallFromNext: iterator.reservationReleaseWasCloseCallFromNext,
				closeAttemptedFromNext: iterator.reservationReleaseWasNextClose,
				terminalReservationErrFromGroupCompletion: iterator.terminalReservationErrFromGroupCompletion,
			})
			releaseObservationsMu.Unlock()
		}
	})
	defer restoreReleaseObserver()

	firstErr := iterator.Close()
	if !errors.Is(firstErr, cleanupErr) || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) {
		t.Fatalf("first Close=%v, want child and reservation failures", firstErr)
	}
	if iterator.inner != child || iterator.retainedReservation != reservation {
		t.Fatal("first Close lost independently retryable child or reservation ownership")
	}
	if iterator.reservationDirectCloseHistoryRequired {
		t.Fatal("refund overlapping a retained child was incorrectly classified as standalone direct-Close history")
	}
	if err := ctx.consumeBytes(32); err != nil {
		t.Fatalf("restore reservation ledger: %v", err)
	}
	if reservation.Context() != ctx || reservation.Bytes() != 32 || ctx.BytesConsumed() != 32 {
		t.Fatalf("repaired reservation state: context=%p want=%p bytes=%d ledger=%d, want same owner and 32/32",
			reservation.Context(), ctx, reservation.Bytes(), ctx.BytesConsumed())
	}

	secondErr := iterator.Close()
	if secondErr != nil {
		t.Fatalf("recovery Close=%v (reservation context=%p want=%p bytes=%d context ledger=%d release attempts=%#v terminalReservationErr=%v reservationReleaseErr=%v reservationHistory=%v closeErr=%v pendingChildErr=%v terminalErr=%v sourceHistoryRequired=%t directCloseHistoryRequired=%t recoveryDiagnosticRequired=%t innerAttached=%t), want successful cleanup after child and reservation retries",
			secondErr, reservation.Context(), ctx, reservation.Bytes(), ctx.BytesConsumed(), releaseObservationsSnapshot(),
			iterator.terminalReservationErr, iterator.reservationReleaseErr, iterator.reservationReleaseHistoryErr,
			iterator.closeErr, iterator.pendingChildErr, iterator.terminalErr, iterator.reservationSourceCloseHistoryRequired,
			iterator.reservationDirectCloseHistoryRequired, iterator.reservationRecoveryDiagnosticRequired, iterator.inner != nil)
	}
	if iterator.inner != nil || iterator.retainedReservation != nil {
		t.Fatal("successful retry retained child or reservation ownership")
	}
	if recovered := iterator.tableIteratorRecoveredReservationCloseDiagnostic(); !errors.Is(recovered, ErrTableRetainedResourceCleanup) {
		t.Fatalf("parent recovery diagnostic=%v, want retained refund history", recovered)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close=%v, want idempotent success without replaying recovered refund", err)
	}
	if child.calls != 2 || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
		t.Fatalf("final cleanup state: child calls=%d reservation bytes=%d context bytes=%d, want 2/0/0",
			child.calls, reservation.Bytes(), ctx.BytesConsumed())
	}
}

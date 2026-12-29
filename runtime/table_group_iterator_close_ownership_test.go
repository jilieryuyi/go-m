package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// P10-1895 exercises the two Group iterator implementations as resource
// owners, independently of the table validation wrappers around them.
func TestGroupIteratorsReleaseOwnedStateAndCacheCloseFailure(t *testing.T) {
	closeFailure := errors.New("group upstream close failed")

	t.Run("materialized lazy group", func(t *testing.T) {
		source := &p8203GroupCloseSource{closeErr: closeFailure}
		iterator := &groupLazyIterator{
			source:       &Table{},
			keys:         []string{"region"},
			aggregations: []TableAggregation{{Name: "count"}},
			comparer:     TextValue("comparer"),
			inner:        source,
			stats:        newTableExecutionStats(),
			nodeID:       "group-node",
		}

		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("first Close()=%v, want upstream failure", err)
		}
		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("second Close()=%v, want cached upstream failure", err)
		}
		if !iterator.closed || iterator.inner != nil || iterator.source != nil ||
			iterator.keys != nil || iterator.aggregations != nil ||
			iterator.comparer.Kind() != KindInvalid || iterator.stats != nil ||
			iterator.nodeID != "" {
			t.Fatal("lazy Group iterator retained owned state after Close")
		}
		if source.closeCalls != 1 {
			t.Fatalf("upstream Close calls=%d, want exactly one", source.closeCalls)
		}
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeFailure) {
			t.Fatalf("Next after Close=(%t,%v), want cached close failure", ok, err)
		}
	})

	t.Run("local streaming group", func(t *testing.T) {
		source := &p8203GroupCloseSource{closeErr: closeFailure}
		resourceContext := NewEvaluationContext()
		reservation := newRetainedByteReservation(resourceContext)
		if err := reservation.Reserve(16); err != nil {
			t.Fatalf("reserve retained bytes: %v", err)
		}
		iterator := &localGroupStreamingIterator{
			inner:                      source,
			inputColumns:               []TableColumn{{Name: "region"}},
			keys:                       []string{"region"},
			aggregations:               []TableAggregation{{Name: "count"}},
			active:                     true,
			activeKeys:                 []Value{TextValue("North")},
			activeKeyBytes:             8,
			activeRows:                 []Value{TextValue("row")},
			candidate:                  TextValue("lookahead"),
			hasCandidate:               true,
			candidateKeys:              []Value{TextValue("South")},
			candidateKeyBytes:          8,
			candidateCharged:           true,
			candidateKeyIndex:          1,
			candidateKeysReady:         true,
			candidateCompareIndex:      1,
			groupBoundary:              true,
			aggregationSubtable:        &Table{},
			aggregationFields:          []RecordField{{Name: "count", Value: NumberFromInt64(1)}},
			aggregationIndex:           1,
			pendingAggregationValue:    NumberFromInt64(2),
			hasPendingAggregationValue: true,
			completedResult:            TextValue("completed"),
			resultReady:                true,
			stats:                      newTableExecutionStats(),
			nodeID:                     "local-group-node",
			resourceContext:            resourceContext,
			retainedReservation:        reservation,
		}

		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("first Close()=%v, want upstream failure", err)
		}
		if err := iterator.Close(); !errors.Is(err, closeFailure) {
			t.Fatalf("second Close()=%v, want cached upstream failure", err)
		}
		if !iterator.closed || iterator.inner != nil || iterator.inputColumns != nil ||
			iterator.keys != nil || iterator.aggregations != nil ||
			iterator.active || iterator.activeKeys != nil || iterator.activeKeyBytes != 0 ||
			iterator.activeRows != nil || iterator.candidate.IsValid() ||
			iterator.hasCandidate || iterator.candidateCharged ||
			iterator.candidateKeys != nil || iterator.candidateKeyBytes != 0 ||
			iterator.candidateKeyIndex != 0 || iterator.candidateKeysReady ||
			iterator.candidateCompareIndex != 0 || iterator.groupBoundary ||
			iterator.aggregationSubtable != nil || iterator.aggregationFields != nil ||
			iterator.aggregationIndex != 0 || iterator.pendingAggregationValue.IsValid() ||
			iterator.hasPendingAggregationValue || iterator.completedResult.IsValid() ||
			iterator.resultReady || iterator.stats != nil || iterator.nodeID != "" ||
			iterator.resourceContext != nil || iterator.retainedReservation != nil {
			t.Fatal("local streaming Group iterator retained owned state after Close")
		}
		if reservation.Bytes() != 0 {
			t.Fatalf("retained reservation bytes=%d after Close, want 0", reservation.Bytes())
		}
		if source.closeCalls != 1 {
			t.Fatalf("upstream Close calls=%d, want exactly one", source.closeCalls)
		}
		_, ok, err := iterator.Next(NewEvaluationContext())
		if ok || !errors.Is(err, closeFailure) {
			t.Fatalf("Next after Close=(%t,%v), want cached close failure", ok, err)
		}
	})
}

type groupLazyRetryableCloseIterator struct {
	closeCalls int
	pending    bool
	firstErr   error
}

func (it *groupLazyRetryableCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupLazyRetryableCloseIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	it.pending = false
	return nil
}

func (it *groupLazyRetryableCloseIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestLazyGroupCloseRetainsPendingChildForRetry(t *testing.T) {
	closeFailure := errors.New("lazy group child cleanup pending")
	child := &groupLazyRetryableCloseIterator{pending: true, firstErr: closeFailure}
	iterator := &groupLazyIterator{
		source:       &Table{},
		keys:         []string{"region"},
		aggregations: []TableAggregation{{Name: "count"}},
		inner:        child,
	}

	if err := iterator.Close(); !errors.Is(err, closeFailure) {
		t.Fatalf("first Close=%v, want child cleanup error", err)
	}
	if iterator.inner != child || !iterator.closed {
		t.Fatal("first Close discarded a child that still owns pending cleanup")
	}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("lazy Group did not expose retained child cleanup ownership")
	}
	if child.closeCalls != 1 {
		t.Fatalf("child Close calls=%d after first attempt, want 1", child.closeCalls)
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("retry Close=%v, want nil after transient child cleanup completed", err)
	}
	if iterator.inner != nil || child.pending {
		t.Fatal("successful child cleanup retry did not detach child")
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("lazy Group still reports cleanup ownership after successful retry")
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close calls=%d after retry, want 2", child.closeCalls)
	}
	if iterator.source != nil || iterator.keys != nil || iterator.aggregations != nil {
		t.Fatal("Close retained materialized Group plan references")
	}
}


type groupCleanupStatePanicIterator struct {
	closeCalls int
	closeErr error
}

func (it *groupCleanupStatePanicIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupCleanupStatePanicIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (*groupCleanupStatePanicIterator) tableIteratorCleanupPending() bool {
	panic("group cleanup-state probe failed")
}

func TestLocalGroupReportsRetainedReservationCleanupOwnership(t *testing.T) {
	context := NewEvaluationContext()
	reservation := newRetainedByteReservation(context)
	if err := reservation.Reserve(16); err != nil {
		t.Fatalf("reserve retained bytes: %v", err)
	}
	iterator := &localGroupStreamingIterator{retainedReservation: reservation}
	if !iterator.tableIteratorCleanupPending() {
		t.Fatal("local Group did not expose retained reservation ownership")
	}
	if !tableIteratorHasRetryableNextError(iterator) {
		t.Fatal("LocalGroup retained reservation ownership was not exposed as retryable work")
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.tableIteratorCleanupPending() {
		t.Fatal("local Group still reports cleanup ownership after reservation release")
	}
	if tableIteratorHasRetryableNextError(iterator) {
		t.Fatal("LocalGroup reported retryable cleanup after reservation release")
	}
}

func TestGroupIteratorsContainChildCleanupStateProbePanics(t *testing.T) {
	for _, tc := range []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{
			name: "materialized lazy group",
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
			closeErr := errors.New("group child close failed")
			child := &groupCleanupStatePanicIterator{closeErr: closeErr}
			iterator := tc.wrap(child)
			state := iterator.(tableIteratorCleanupState)

			firstErr := iterator.Close()
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Close() = %v, want child close error", firstErr)
			}
			if firstErr == nil || !strings.Contains(firstErr.Error(), "cleanup-state query panicked") {
				t.Fatalf("first Close() = %v, want contained cleanup-state panic diagnostic", firstErr)
			}
			_, nextOK, nextErr := iterator.Next(NewEvaluationContext())
			if nextOK || !errors.Is(nextErr, closeErr) || !strings.Contains(nextErr.Error(), "cleanup-state query panicked") {
				t.Fatalf("Next after pending child cleanup = (ok=%t, err=%v), want the pending child diagnostic", nextOK, nextErr)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("Group detached child after cleanup-state probe panic")
			}
			if child.closeCalls != 1 {
				t.Fatalf("child Close calls = %d, want 1", child.closeCalls)
			}

			retryErr := iterator.Close()
			if retryErr == nil || !strings.Contains(retryErr.Error(), "cleanup-state query panicked") {
				t.Fatalf("retry Close() = %v, want contained cleanup-state panic diagnostic", retryErr)
			}
			if !state.tableIteratorCleanupPending() {
				t.Fatal("Group lost child ownership after repeated cleanup-state probe panic")
			}
			if child.closeCalls != 2 {
				t.Fatalf("child Close calls after retry = %d, want 2", child.closeCalls)
			}
		})
	}
}


// A canceled caller must not mask diagnostics from an iterator that is
// already closed. This matches the closed-result precedence used by the
// other table iterator families.
func TestGroupIteratorsPreserveClosedDiagnosticsBeforeCancellation(t *testing.T) {
	terminalFailure := errors.New("group terminal diagnostic")
	closeFailure := errors.New("group close diagnostic")
	for _, tc := range []struct {
		name  string
		build func(error, error) TableRowIterator
	}{
		{
			name: "materialized lazy group",
			build: func(terminalErr, closeErr error) TableRowIterator {
				return &groupLazyIterator{closed: true, terminalErr: terminalErr, closeErr: closeErr}
			},
		},
		{
			name: "local streaming group",
			build: func(terminalErr, closeErr error) TableRowIterator {
				return &localGroupStreamingIterator{closed: true, terminalErr: terminalErr, closeErr: closeErr}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			cancel()
			iterator := tc.build(terminalFailure, closeFailure)
			_, ok, err := iterator.Next(NewEvaluationContextWithContext(host))
			if ok || !errors.Is(err, terminalFailure) || !errors.Is(err, closeFailure) {
				t.Fatalf("Next on closed iterator with canceled context = (ok=%t, err=%v), want terminal and close diagnostics", ok, err)
			}
			if errors.Is(err, context.Canceled) {
				t.Fatalf("Next returned caller cancellation instead of the closed diagnostics: %v", err)
			}
		})
	}
}

// groupLazyDiagnosticOnRetryIterator reports a diagnostic on the retry that
// completes cleanup. The owner must detach it while retaining that diagnostic.
type groupLazyDiagnosticOnRetryIterator struct {
	closeCalls int
	pending    bool
	firstErr   error
	retryErr   error
}

func (it *groupLazyDiagnosticOnRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupLazyDiagnosticOnRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	it.pending = false
	return it.retryErr
}

func (it *groupLazyDiagnosticOnRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestLazyGroupCachesDiagnosticWhenChildCleanupRetryCompletes(t *testing.T) {
	firstFailure := errors.New("lazy Group child cleanup pending")
	retryDiagnostic := errors.New("lazy Group child cleanup completed with diagnostic")
	child := &groupLazyDiagnosticOnRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &groupLazyIterator{inner: child}

	if err := iterator.Close(); !errors.Is(err, firstFailure) {
		t.Fatalf("first Close() = %v, want pending child failure", err)
	}
	if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatal("first Close() discarded child cleanup ownership")
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed cleanup diagnostic", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful cleanup retry did not detach child")
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close() calls = %d, want 2", child.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("terminal Close() = %v, want cached completed diagnostic", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, retryDiagnostic) {
		t.Fatalf("Next() after Close() = (ok=%t, err=%v), want cached completed diagnostic", ok, err)
	}
	if child.closeCalls != 2 {
		t.Fatalf("terminal cleanup replayed child Close(): calls=%d, want 2", child.closeCalls)
	}
}

// groupLocalDiagnosticOnRetryIterator reports a diagnostic on the retry that
// completes cleanup, matching the lazy Group child lifecycle contract.
type groupLocalDiagnosticOnRetryIterator struct {
	closeCalls int
	pending    bool
	firstErr   error
	retryErr   error
}

func (it *groupLocalDiagnosticOnRetryIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *groupLocalDiagnosticOnRetryIterator) Close() error {
	it.closeCalls++
	if it.closeCalls == 1 {
		return it.firstErr
	}
	it.pending = false
	return it.retryErr
}

func (it *groupLocalDiagnosticOnRetryIterator) tableIteratorCleanupPending() bool {
	return it.pending
}

func TestLocalGroupCachesDiagnosticWhenChildCleanupRetryCompletes(t *testing.T) {
	firstFailure := errors.New("local Group child cleanup pending")
	retryDiagnostic := errors.New("local Group child cleanup completed with diagnostic")
	child := &groupLocalDiagnosticOnRetryIterator{
		pending:  true,
		firstErr: firstFailure,
		retryErr: retryDiagnostic,
	}
	iterator := &localGroupStreamingIterator{inner: child}

	if err := iterator.Close(); !errors.Is(err, firstFailure) {
		t.Fatalf("first Close() = %v, want pending child failure", err)
	}
	if iterator.inner != child || !iterator.tableIteratorCleanupPending() {
		t.Fatal("first Close() discarded child cleanup ownership")
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("retry Close() = %v, want completed cleanup diagnostic", err)
	}
	if iterator.inner != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful cleanup retry did not detach child")
	}
	if child.closeCalls != 2 {
		t.Fatalf("child Close() calls = %d, want 2", child.closeCalls)
	}

	if err := iterator.Close(); !errors.Is(err, retryDiagnostic) {
		t.Fatalf("terminal Close() = %v, want cached completed diagnostic", err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(err, retryDiagnostic) {
		t.Fatalf("Next() after Close() = (ok=%t, err=%v), want cached completed diagnostic", ok, err)
	}
	if child.closeCalls != 2 {
		t.Fatalf("terminal cleanup replayed child Close(): calls=%d, want 2", child.closeCalls)
	}
}


func TestLocalGroupCloseAttemptProvenanceIsIndependentOfPendingDiagnostic(t *testing.T) {
	join := &streamJoinIterator{
		leftDone:        true,
		pendingChildErr: errors.New("probe cleanup pending without Close attempt"),
	}
	iterator := &localGroupStreamingIterator{
		inner:           join,
		pendingChildErr: errors.New("local group cleanup handoff pending"),
	}
	if attempted, known := tableIteratorCloseAttemptState(iterator); attempted || !known {
		t.Fatalf("pending-only LocalGroup close state=(%t,%t), want (false,true)", attempted, known)
	}
	if hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("LocalGroup promoted a pending cleanup diagnostic to Close-attempt provenance")
	}
	if !tableIteratorHasRetryableNextError(iterator) {
		t.Fatal("LocalGroup pending cleanup diagnostic was not exposed as retryable")
	}

	// Clearing an ancestor retry boundary must clear both LocalGroup's
	// marker and the retained child's marker, not just the outer owner.
	join.leftCloseAttemptedFromNext = true
	iterator.closeAttemptedFromNext = true
	if attempted, known := tableIteratorCloseAttemptState(iterator); !attempted || !known {
		t.Fatalf("Next-owned LocalGroup close state=(%t,%t), want (true,true)", attempted, known)
	}
	if !hasTableIteratorCloseAttempted(iterator) {
		t.Fatal("LocalGroup hid its actual Next-owned Close attempt")
	}
	clearTableIteratorCloseAttemptedFromNext(iterator)
	if attempted, known := tableIteratorCloseAttemptState(iterator); attempted || !known {
		t.Fatalf("cleared LocalGroup close state=(%t,%t), want (false,true)", attempted, known)
	}
	if join.leftCloseAttemptedFromNext {
		t.Fatal("LocalGroup retry boundary left the retained StreamJoin Next-close marker armed")
	}

	// Equality cleanup is a second retained ownership branch, separate from
	// LocalGroup.inner. Its nested table cursors must advance at the same retry
	// boundary or Equality.Close can consume a stale one-shot deferral.
	equalityJoin := &streamJoinIterator{leftCloseAttemptedFromNext: true}
	iterator.candidateEquality = &valueEqualityState{
		pending: []valueEqualityPair{{leftTableIterator: equalityJoin}},
	}
	clearTableIteratorCloseAttemptedFromNext(iterator)
	if equalityJoin.leftCloseAttemptedFromNext {
		t.Fatal("LocalGroup retry boundary left candidate Equality's nested StreamJoin marker armed")
	}

	// A StreamJoin can itself retain a structural Equality state for its
	// composite-key fallback. Clearing the Join boundary must reach those
	// nested cursors too, not only the probe-side left iterator.
	joinEqualityCursor := &streamJoinIterator{leftCloseAttemptedFromNext: true}
	joinEqualityLeaf := &streamJoinIterator{leftCloseAttemptedFromNext: true}
	joinEqualityCursor.pendingEquality = &valueEqualityState{
		pending: []valueEqualityPair{{rightTableIterator: joinEqualityLeaf}},
	}
	clearTableIteratorCloseAttemptedFromNext(joinEqualityCursor)
	if joinEqualityCursor.leftCloseAttemptedFromNext || joinEqualityLeaf.leftCloseAttemptedFromNext {
		t.Fatal("StreamJoin retry boundary left its own or Equality-owned close marker armed")
	}
}

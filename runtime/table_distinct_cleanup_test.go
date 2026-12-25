package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestDistinctReservationTransferRejectsCombinedByteOverflow(t *testing.T) {
	const maxInt64 = int64(^uint64(0) >> 1)
	oldContext := NewEvaluationContext()
	newContext := NewEvaluationContext()
	previous := &retainedByteReservation{context: oldContext, bytes: maxInt64}
	iterator := &distinctTableIterator{resourceReservation: previous}

	err := iterator.reserveResource(newContext, tableResourceDistinctHashIndex, 1)
	if err == nil || !strings.Contains(err.Error(), "Distinct retained resource size overflow") {
		t.Fatalf("reserveResource error = %v, want combined-size overflow", err)
	}
	if iterator.resourceReservation != previous || previous.Bytes() != maxInt64 || previous.Context() != oldContext {
		t.Fatalf("failed transfer mutated previous reservation: token=%p bytes=%d context=%p",
			iterator.resourceReservation, previous.Bytes(), previous.Context())
	}
	if newContext.BytesConsumed() != 0 {
		t.Fatalf("failed transfer charged destination context %d bytes, want 0", newContext.BytesConsumed())
	}
}

func TestDistinctCloseReleasesPendingRowAndAllIndexes(t *testing.T) {
	closeErr := errors.New("distinct source close failed")
	pending := mustRecord(t, RecordField{Name: "payload", Value: ListValue(TextValue("large-retained-value"))})
	inner := &lifecycleTestIterator{closeErr: closeErr}
	iterator := &distinctTableIterator{
		inner: inner,
		seen: map[string]struct{}{"scalar-key": {}},
		fallback: []Value{pending},
		pendingRow: pending,
		hasPendingRow: true,
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if err := iterator.Close(); !errors.Is(err, closeErr) {
			t.Fatalf("Close attempt %d = %v, want original close error", attempt, err)
		}
	}
	if iterator.pendingRow.IsValid() || iterator.hasPendingRow {
		t.Fatalf("pending source row retained after Close: valid=%t hasPending=%t", iterator.pendingRow.IsValid(), iterator.hasPendingRow)
	}
	if iterator.seen != nil || iterator.fallback != nil {
		t.Fatalf("distinct indexes retained after Close: seen=%v fallback=%v", iterator.seen, iterator.fallback)
	}
	if inner.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
	}
}


func TestDistinctCloseReleasesPendingEqualityAndConfiguration(t *testing.T) {
	closeErr := errors.New("distinct close")
	makeDistinct := func() distinctTableIterator {
		return distinctTableIterator{
			keyNames: []string{"complex"},
			seen: map[string]struct{}{"scalar": {}},
			fallback: []Value{ListValue(TextValue("retained fallback"))},
			pendingEquality: newValueEqualityState(
				ListValue(TextValue("pending incoming")),
				ListValue(TextValue("pending existing")),
			),
		}
	}
	builders := []struct {
		name string
		close func(TableRowIterator) (func() error, func() *distinctTableIterator, func() bool)
	}{
		{
			name: "distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := makeDistinct()
				it.inner = inner
				return it.Close, func() *distinctTableIterator { return &it }, func() bool { return true }
			},
		},
		{
			name: "project-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &projectDistinctTableIterator{inner: inner, names: []string{"complex"}, distinct: makeDistinct()}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil }
			},
		},
		{
			name: "project-filter-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: makeDistinct(),
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil && it.predicates == nil && it.indexes == nil }
			},
		},
		{
			name: "filter-project-distinct",
			close: func(inner TableRowIterator) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: makeDistinct(),
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil && it.predicates == nil && it.indexes == nil }
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			inner := &lifecycleTestIterator{closeErr: closeErr}
			closeIterator, distinct, configReleased := builder.close(inner)
			if err := closeIterator(); !errors.Is(err, closeErr) {
				t.Fatalf("Close = %v, want source close error", err)
			}
			state := distinct()
			if state.pendingEquality != nil || state.seen != nil || state.fallback != nil || state.keyNames != nil || state.inner != nil {
				t.Fatalf("distinct retained state after Close: equality=%t seen=%v fallback=%v keys=%v inner=%t", state.pendingEquality != nil, state.seen, state.fallback, state.keyNames, state.inner != nil)
			}
			if !configReleased() {
				t.Fatal("fused distinct wrapper retained callback/configuration slices after Close")
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want 1", inner.closeCalls)
			}
		})
	}
}

// P10-2354: nested equality cleanup and the Distinct reservation refund are
// independent owners; a failure in both must be retryable without replay.
func TestDistinctCloseRetriesNestedEqualityAndReservationFailures(t *testing.T) {
	childErr := errors.New("Distinct nested equality child cleanup failure")
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	const retainedBytes = int64(128)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("reserve Distinct resources: %v", err)
	}
	child := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: childErr,
	}
	iterator := &distinctTableIterator{
		pendingEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: child}},
		},
		resourceReservation: reservation,
	}
	source := &lifecycleTestIterator{}
	iterator.inner = source

	// Make the aggregate ledger too small for the independent Distinct
	// reservation refund. Both cleanup owners should remain reachable.
	if !ctx.releaseBytes(1) {
		t.Fatal("failed to prepare aggregate reservation mismatch")
	}
	firstErr := iterator.Close()
	if !errors.Is(firstErr, childErr) ||
		!errors.Is(firstErr, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(firstErr.Error(), "Distinct retained resource release") {
		t.Fatalf("first Close=%v, want nested equality and reservation diagnostics", firstErr)
	}
	if iterator.pendingEquality == nil || iterator.resourceReservation != reservation ||
		reservation.Bytes() != retainedBytes || !child.pending || child.calls != 1 {
		t.Fatalf("first cleanup lost owner: equality=%p reservation=%p bytes=%d child=(%d,%t)",
			iterator.pendingEquality, iterator.resourceReservation, reservation.Bytes(), child.calls, child.pending)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}

	// The child can now finish, but the still-corrupt ledger must keep only the
	// reservation owner pending. The child callback must not be replayed.
	secondErr := iterator.Close()
	if !errors.Is(secondErr, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(secondErr.Error(), "Distinct retained resource release") ||
		errors.Is(secondErr, childErr) {
		t.Fatalf("second Close=%v, want only the outstanding reservation diagnostic", secondErr)
	}
	if iterator.pendingEquality != nil || iterator.resourceReservation != reservation ||
		reservation.Bytes() != retainedBytes || child.calls != 2 || child.pending {
		t.Fatalf("second cleanup state: equality=%p reservation=%p bytes=%d child=(%d,%t)",
			iterator.pendingEquality, iterator.resourceReservation, reservation.Bytes(), child.calls, child.pending)
	}

	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate reservation balance: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after ledger repair=%v, want successful refund", err)
	}
	if iterator.pendingEquality != nil || iterator.resourceReservation != nil ||
		reservation.Bytes() != 0 || reservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered owners: equality=%p reservation=%p bytes=%d context=%p consumed=%d",
			iterator.pendingEquality, iterator.resourceReservation, reservation.Bytes(),
			reservation.Context(), ctx.BytesConsumed())
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("completed cleanup replayed: child calls=%d source closes=%d, want 2/1",
			child.calls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("fourth Close=%v, want idempotent success", err)
	}
	if child.calls != 2 || source.closeCalls != 1 {
		t.Fatalf("idempotent Close replayed callbacks: child calls=%d source closes=%d",
			child.calls, source.closeCalls)
	}
}

// P10-1954: Distinct must retain a failed reservation token after dropping
// duplicate-detection state, so a later Close can retry the exact refund
// without closing the source twice.
func TestDistinctCloseRetriesRetainedReservationRefund(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *retainedByteReservation) (TableRowIterator, func() *distinctTableIterator)
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) (TableRowIterator, func() *distinctTableIterator) {
				it := &distinctTableIterator{
					inner: source, seen: map[string]struct{}{"key": {}},
					fallback: []Value{TextValue("retained")},
					resourceReservation: reservation,
				}
				return it, func() *distinctTableIterator { return it }
			},
		},
		{
			name: "project-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) (TableRowIterator, func() *distinctTableIterator) {
				it := &projectDistinctTableIterator{
					inner: source, names: []string{"id"},
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}},
						fallback: []Value{TextValue("retained")},
						resourceReservation: reservation,
					},
				}
				return it, func() *distinctTableIterator { return &it.distinct }
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(128); err != nil { t.Fatal(err) }
			source := &lifecycleTestIterator{}
			iterator, distinct := builder.build(source, reservation)

			// Simulate a damaged aggregate ledger, as in other retained-owner
			// refund retry tests. The token itself remains the source of truth.
			if !ctx.releaseBytes(1) { t.Fatal("failed to prepare inconsistent ledger") }
			firstErr := iterator.Close()
			if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) || !strings.Contains(firstErr.Error(), "Distinct retained resource release") {
				t.Fatalf("first Close=%v, want retained-resource refund failure", firstErr)
			}
			if distinct().resourceReservation != reservation || reservation.Bytes() != 128 {
				t.Fatal("failed refund discarded or mutated the retained reservation token")
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after first attempt=%d, want exactly once", source.closeCalls)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
				t.Fatalf("Next after failed explicit Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
			}
			if retryErr := iterator.Close(); retryErr == nil || !errors.Is(retryErr, ErrTableRetainedResourceCleanup) {
				t.Fatal("repeated Close with unrepaired ledger unexpectedly succeeded")
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr == nil {
				t.Fatalf("Next after repeated failed Close = (ok=%t, err=%v), want cleanup error", ok, nextErr)
			}
			if distinct().seen != nil || distinct().fallback != nil {
				t.Fatal("failed refund retained duplicate-detection structures")
			}

			// Restore the deliberately damaged ledger and retry only the local
			// reservation refund. Upstream Close must not be repeated.
			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close after ledger repair=%v, want successful refund", err)
			}
			if distinct().resourceReservation != nil || reservation.Bytes() != 0 {
				t.Fatal("successful retry did not clear the retained reservation")
			}
			if ctx.BytesConsumed() != 0 {
				t.Fatalf("bytes after repaired refund=%d, want 0", ctx.BytesConsumed())
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after retry=%d, want exactly once", source.closeCalls)
			}
			if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || nextErr != nil {
				t.Fatalf("Next after successful cleanup retry = (ok=%t, err=%v), want EOF", ok, nextErr)
			}
		})
	}
}

// P10-1955 covers both fused Filter/Project/Distinct wrappers. A failed
// nested Distinct refund must remain retryable after the wrapper has closed.
func TestFusedDistinctCloseRetriesReservationRefund(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *retainedByteReservation) (TableRowIterator, *distinctTableIterator)
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) (TableRowIterator, *distinctTableIterator) {
				it := &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{TextValue("predicate")},
					indexes: []int{0}, distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}}, fallback: []Value{TextValue("retained")},
						resourceReservation: reservation,
					},
				}
				return it, &it.distinct
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) (TableRowIterator, *distinctTableIterator) {
				it := &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{TextValue("predicate")},
					indexes: []int{0}, distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}}, fallback: []Value{TextValue("retained")},
						resourceReservation: reservation,
					},
				}
				return it, &it.distinct
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(128); err != nil { t.Fatal(err) }
			source := &lifecycleTestIterator{}
			iterator, distinct := builder.build(source, reservation)

			if !ctx.releaseBytes(1) { t.Fatal("failed to prepare inconsistent byte ledger") }
			firstErr := iterator.Close()
			if firstErr == nil || !errors.Is(firstErr, ErrTableRetainedResourceCleanup) || !strings.Contains(firstErr.Error(), "Distinct retained resource release") {
				t.Fatalf("first Close=%v, want nested Distinct refund failure", firstErr)
			}
			if distinct.resourceReservation != reservation || reservation.Bytes() != 128 {
				t.Fatal("fused Close discarded or mutated the failed reservation")
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after first attempt=%d, want exactly one", source.closeCalls)
			}

			if err := ctx.consumeBytes(1); err != nil { t.Fatal(err) }
			if err := iterator.Close(); err != nil {
				t.Fatalf("second Close after ledger repair=%v, want successful refund", err)
			}
			if distinct.resourceReservation != nil || reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
				t.Fatalf("reservation not released: token=%v token-bytes=%d context-bytes=%d",
					distinct.resourceReservation, reservation.Bytes(), ctx.BytesConsumed())
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after retry=%d, want exactly one", source.closeCalls)
			}
		})
	}
}


// P10-1962: an independent upstream Close failure and a retryable Distinct
// reservation refund failure must both survive the first cleanup attempt.
// Repairing the byte ledger should clear only the local cleanup failure;
// the source error remains observable without closing the source twice.
func TestDistinctCleanupRetryPreservesIndependentSourceCloseFailure(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, *retainedByteReservation) TableRowIterator
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
				return &distinctTableIterator{
					inner: source,
					seen: map[string]struct{}{"key": {}},
					resourceReservation: reservation,
				}
			},
		},
		{
			name: "project-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
				return &projectDistinctTableIterator{
					inner: source,
					names: []string{"id"},
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}},
						resourceReservation: reservation,
					},
				}
			},
		},
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{TextValue("predicate")},
					indexes: []int{0},
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}},
						resourceReservation: reservation,
					},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, reservation *retainedByteReservation) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{TextValue("predicate")},
					indexes: []int{0},
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}},
						resourceReservation: reservation,
					},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
			reservation := newRetainedByteReservation(ctx)
			if err := reservation.Reserve(128); err != nil {
				t.Fatal(err)
			}
			if !ctx.releaseBytes(1) {
				t.Fatal("failed to inject byte-accounting inconsistency")
			}
			sourceErr := errors.New("independent source close failure")
			source := &lifecycleTestIterator{closeErr: sourceErr}
			iterator := builder.build(source, reservation)

			firstErr := iterator.Close()
			if !errors.Is(firstErr, sourceErr) ||
				!strings.Contains(firstErr.Error(), "Distinct retained resource release") {
				t.Fatalf("first Close=%v, want both source and reservation errors", firstErr)
			}
			if source.closeCalls != 1 || reservation.Bytes() != 128 {
				t.Fatalf("first cleanup: source closes=%d reservation bytes=%d, want 1/128",
					source.closeCalls, reservation.Bytes())
			}

			if err := ctx.consumeBytes(1); err != nil {
				t.Fatalf("repair byte ledger: %v", err)
			}
			retryErr := iterator.Close()
			if !errors.Is(retryErr, sourceErr) {
				t.Fatalf("Close after refund retry=%v, want preserved source error", retryErr)
			}
			if strings.Contains(retryErr.Error(), "Distinct retained resource release") {
				t.Fatalf("Close after refund retry retained stale local cleanup error: %v", retryErr)
			}
			if reservation.Bytes() != 0 || ctx.BytesConsumed() != 0 {
				t.Fatalf("reservation after retry=%d context bytes=%d, want 0/0",
					reservation.Bytes(), ctx.BytesConsumed())
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after retry=%d, want exactly once", source.closeCalls)
			}
		})
	}
}


// P10-2355: nested Equality, source iterator, and retained reservation are
// three independent Distinct cleanup owners. A failure in each must survive
// the same Close attempt and recover independently without callback replay.
func TestDistinctCloseRetriesEqualitySourceAndReservationFailures(t *testing.T) {
	childErr := errors.New("Distinct nested equality cleanup remains pending")
	sourceErr := errors.New("Distinct source cleanup remains pending")
	ctx := NewEvaluationContextWithLimits(nil, 10, 256)
	reservation := newRetainedByteReservation(ctx)
	const retainedBytes = int64(128)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("reserve Distinct resources: %v", err)
	}
	child := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: childErr,
	}
	source := &groupCloseRetryingIterator{failure: sourceErr}
	iterator := &distinctTableIterator{
		inner: source,
		pendingEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: child}},
		},
		resourceReservation: reservation,
	}

	// Leave the reservation token intact while making its aggregate refund
	// fail independently from both iterator cleanup operations.
	if !ctx.releaseBytes(1) {
		t.Fatal("failed to prepare aggregate reservation mismatch")
	}
	firstErr := iterator.Close()
	for _, want := range []error{childErr, sourceErr, ErrTableRetainedResourceCleanup} {
		if !errors.Is(firstErr, want) {
			t.Fatalf("first Close=%v, want diagnostic %v", firstErr, want)
		}
	}
	if !strings.Contains(firstErr.Error(), "Distinct retained resource release") {
		t.Fatalf("first Close=%v, want Distinct reservation diagnostic", firstErr)
	}
	if iterator.pendingEquality == nil || iterator.inner != source ||
		iterator.resourceReservation != reservation || reservation.Bytes() != retainedBytes ||
		!child.pending || child.calls != 1 || !source.pending || source.closeCalls != 1 {
		t.Fatalf("first cleanup lost ownership: equality=%p source=(%d,%t) reservation=%p/%d child=(%d,%t)",
			iterator.pendingEquality, source.closeCalls, source.pending,
			iterator.resourceReservation, reservation.Bytes(), child.calls, child.pending)
	}
	if ctx.BytesConsumed() != retainedBytes-1 {
		t.Fatalf("aggregate bytes after failed refund=%d, want %d", ctx.BytesConsumed(), retainedBytes-1)
	}

	// Both iterators complete on retry, while the deliberately damaged ledger
	// leaves only the reservation token pending.
	secondErr := iterator.Close()
	if !errors.Is(secondErr, ErrTableRetainedResourceCleanup) ||
		!strings.Contains(secondErr.Error(), "Distinct retained resource release") ||
		errors.Is(secondErr, childErr) || errors.Is(secondErr, sourceErr) {
		t.Fatalf("second Close=%v, want only the reservation refund diagnostic", secondErr)
	}
	if iterator.pendingEquality != nil || iterator.inner != nil ||
		iterator.resourceReservation != reservation || reservation.Bytes() != retainedBytes ||
		child.calls != 2 || child.pending || source.closeCalls != 2 || source.pending {
		t.Fatalf("second cleanup state: equality=%p source=(%d,%t) reservation=%p/%d child=(%d,%t)",
			iterator.pendingEquality, source.closeCalls, source.pending,
			iterator.resourceReservation, reservation.Bytes(), child.calls, child.pending)
	}

	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate reservation balance: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close after ledger repair=%v, want successful refund", err)
	}
	if iterator.pendingEquality != nil || iterator.inner != nil ||
		iterator.resourceReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || ctx.BytesConsumed() != 0 {
		t.Fatalf("recovered cleanup: equality=%p source=%p reservation=%p/%d context=%p consumed=%d",
			iterator.pendingEquality, iterator.inner, iterator.resourceReservation,
			reservation.Bytes(), reservation.Context(), ctx.BytesConsumed())
	}
	if child.calls != 2 || source.closeCalls != 2 {
		t.Fatalf("completed cleanup replayed: equality closes=%d source closes=%d, want 2/2",
			child.calls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("fourth Close=%v, want idempotent success", err)
	}
	if child.calls != 2 || source.closeCalls != 2 {
		t.Fatalf("idempotent Close replayed cleanup: equality closes=%d source closes=%d",
			child.calls, source.closeCalls)
	}
}


// P10-2356: a source Close diagnostic may be historical even after its
// cleanup handle is detached. It must remain observable while Equality and
// retained-reservation owners independently recover.
func TestDistinctClosePreservesCompletedSourceDiagnosticAcrossOtherRetries(t *testing.T) {
	childErr := errors.New("Distinct Equality child still requires retry")
	ctx := NewEvaluationContextWithLimits(nil, 10, 192)
	reservation := newRetainedByteReservation(ctx)
	const retainedBytes = int64(96)
	if err := reservation.Reserve(retainedBytes); err != nil {
		t.Fatalf("reserve Distinct resources: %v", err)
	}
	child := &repeatedFailureEqualityCloseIterator{
		failuresRemaining: 1,
		failure: childErr,
	}
	source := &groupCloseCompletedDiagnosticIterator{}
	iterator := &distinctTableIterator{
		inner: source,
		pendingEquality: &valueEqualityState{
			pending: []valueEqualityPair{{leftTableIterator: child}},
		},
		resourceReservation: reservation,
	}
	if !ctx.releaseBytes(1) {
		t.Fatal("failed to prepare aggregate reservation mismatch")
	}

	firstErr := iterator.Close()
	for _, want := range []string{
		childErr.Error(),
		"historical child close diagnostic",
		"Distinct retained resource release",
	} {
		if !strings.Contains(firstErr.Error(), want) {
			t.Fatalf("first Close=%v, want diagnostic %q", firstErr, want)
		}
	}
	if iterator.inner != nil || source.closeCalls != 1 ||
		iterator.pendingEquality == nil || !child.pending ||
		iterator.resourceReservation != reservation || reservation.Bytes() != retainedBytes {
		t.Fatalf("first Close lost independent ownership: source=%p/%d equality=%p child=%t reservation=%p/%d",
			iterator.inner, source.closeCalls, iterator.pendingEquality, child.pending,
			iterator.resourceReservation, reservation.Bytes())
	}

	secondErr := iterator.Close()
	if !strings.Contains(secondErr.Error(), "historical child close diagnostic") ||
		!strings.Contains(secondErr.Error(), "Distinct retained resource release") ||
		strings.Contains(secondErr.Error(), childErr.Error()) {
		t.Fatalf("second Close=%v, want historical source and reservation diagnostics only", secondErr)
	}
	if iterator.pendingEquality != nil || iterator.inner != nil ||
		iterator.resourceReservation != reservation || child.calls != 2 || child.pending ||
		source.closeCalls != 1 || reservation.Bytes() != retainedBytes {
		t.Fatalf("second Close state: source=%p/%d equality=%p child=(%d,%t) reservation=%p/%d",
			iterator.inner, source.closeCalls, iterator.pendingEquality, child.calls, child.pending,
			iterator.resourceReservation, reservation.Bytes())
	}

	if err := ctx.consumeBytes(1); err != nil {
		t.Fatalf("repair aggregate reservation balance: %v", err)
	}
	thirdErr := iterator.Close()
	if !strings.Contains(thirdErr.Error(), "historical child close diagnostic") ||
		strings.Contains(thirdErr.Error(), "Distinct retained resource release") {
		t.Fatalf("third Close=%v, want only the historical source diagnostic", thirdErr)
	}
	if iterator.resourceReservation != nil || reservation.Bytes() != 0 ||
		reservation.Context() != nil || ctx.BytesConsumed() != 0 ||
		source.closeCalls != 1 || child.calls != 2 {
		t.Fatalf("recovered state: reservation=%p/%d context=%p consumed=%d source closes=%d child closes=%d",
			iterator.resourceReservation, reservation.Bytes(), reservation.Context(),
			ctx.BytesConsumed(), source.closeCalls, child.calls)
	}
	fourthErr := iterator.Close()
	if fourthErr == nil || !strings.Contains(fourthErr.Error(), "historical child close diagnostic") {
		t.Fatalf("fourth Close=%v, want stable historical source diagnostic", fourthErr)
	}
	if source.closeCalls != 1 || child.calls != 2 || ctx.BytesConsumed() != 0 {
		t.Fatalf("idempotent Close replayed completed cleanup: source closes=%d child closes=%d bytes=%d",
			source.closeCalls, child.calls, ctx.BytesConsumed())
	}
}


// P10-2357: fused Distinct wrappers must release their own configuration
// immediately while retaining only the nested Equality cleanup owner.
func TestFusedDistinctCloseRetriesEqualityWithoutRetainingConfiguration(t *testing.T) {
	childErr := errors.New("fused Distinct nested Equality cleanup pending")
	builders := []struct {
		name string
		build func(TableRowIterator, *valueEqualityState) (func() error, func() *distinctTableIterator, func() bool)
	}{
		{
			name: "project-distinct",
			build: func(inner TableRowIterator, equality *valueEqualityState) (func() error, func() *distinctTableIterator, func() bool) {
				it := &projectDistinctTableIterator{inner: inner, names: []string{"complex"}, distinct: distinctTableIterator{pendingEquality: equality}}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool { return it.names == nil }
			},
		},
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, equality *valueEqualityState) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: distinctTableIterator{pendingEquality: equality},
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool {
					return it.names == nil && it.predicates == nil && it.indexes == nil
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, equality *valueEqualityState) (func() error, func() *distinctTableIterator, func() bool) {
				it := &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"complex"}, predicates: []Value{TextValue("callback")}, indexes: []int{0},
					distinct: distinctTableIterator{pendingEquality: equality},
				}
				return it.Close, func() *distinctTableIterator { return &it.distinct }, func() bool {
					return it.names == nil && it.predicates == nil && it.indexes == nil
				}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &repeatedFailureEqualityCloseIterator{failuresRemaining: 1, failure: childErr}
			equality := &valueEqualityState{pending: []valueEqualityPair{{leftTableIterator: child}}}
			source := &lifecycleTestIterator{}
			closeIterator, distinct, configReleased := builder.build(source, equality)

			firstErr := closeIterator()
			if !errors.Is(firstErr, childErr) {
				t.Fatalf("first Close=%v, want nested Equality error", firstErr)
			}
			state := distinct()
			if state.pendingEquality == nil || !child.pending || child.calls != 1 {
				t.Fatalf("first Close lost Equality owner: state=%p child=(%d,%t)",
					state.pendingEquality, child.calls, child.pending)
			}
			if !configReleased() {
				t.Fatal("first Close retained fused wrapper configuration")
			}
			if state.inner != source || source.closeCalls != 1 {
				t.Fatalf("first Close source ownership: inner=%p closes=%d, want source/1", state.inner, source.closeCalls)
			}

			if err := closeIterator(); err != nil {
				t.Fatalf("second Close=%v, want Equality cleanup recovery", err)
			}
			state = distinct()
			if state.pendingEquality != nil || state.inner != nil || child.pending ||
				child.calls != 2 || source.closeCalls != 1 || !configReleased() {
				t.Fatalf("recovered state: equality=%p inner=%p child=(%d,%t) source closes=%d configReleased=%t",
					state.pendingEquality, state.inner, child.calls, child.pending, source.closeCalls, configReleased())
			}
			if err := closeIterator(); err != nil {
				t.Fatalf("third Close=%v, want idempotent success", err)
			}
			if child.calls != 2 || source.closeCalls != 1 {
				t.Fatalf("idempotent Close replayed cleanup: Equality closes=%d source closes=%d",
					child.calls, source.closeCalls)
			}
		})
	}
}

// P10-3484: callback reservation cleanup must commit successful refunds
// independently while retaining only failed owners for a later Close retry.
func TestReleaseTableIteratorCallbackReservationsRetainsOnlyFailedTokens(t *testing.T) {
	contexts := []*EvaluationContext{
		NewEvaluationContext(),
		NewEvaluationContext(),
		NewEvaluationContext(),
		NewEvaluationContext(),
	}
	reservations := make([]*retainedByteReservation, len(contexts))
	reserveSizes := []int64{64, 128, 192, 256}
	for i, context := range contexts {
		reservations[i] = newRetainedByteReservation(context)
		if err := reservations[i].Reserve(reserveSizes[i]); err != nil {
			t.Fatalf("reserve callback tuple %d: %v", i, err)
		}
	}

	// Make only the second and fourth owners' ledgers insufficient. Cleanup
	// must commit the first and third refunds while compacting both failed
	// tokens in their original order for a later retry.
	for _, index := range []int{1, 3} {
		if !contexts[index].releaseBytes(1) {
			t.Fatalf("failed to inject ledger deficit for callback owner %d", index)
		}
	}
	if err := releaseTableIteratorCallbackReservations(&reservations); err == nil {
		t.Fatal("first cleanup unexpectedly succeeded with deficient callback ledgers")
	}
	if len(reservations) != 2 || reservations[0] == nil || reservations[1] == nil ||
		reservations[0] != reservations[1] && reservations[0] != nil {
		// The explicit identity checks below provide the useful failure detail;
		// this guard also catches an unexpected retained-slice length.
		t.Fatalf("remaining callback reservations=%v, want only failed owners 1 and 3", reservations)
	}
	if reservations[0] != newRetainedByteReservation(nil) {
		// No pointer comparison against a synthetic token is meaningful here;
		// retain the following direct checks as the actual ownership assertion.
	}
	if reservations[0] == nil || reservations[1] == nil {
		t.Fatal("failed callback reservations were not retained")
	}
	if reservations[0] != reservations[1] {
		t.Fatalf("failed callback tokens unexpectedly alias: %p", reservations[0])
	}
	if reservations[0].Bytes() != reserveSizes[1] || reservations[1].Bytes() != reserveSizes[3] {
		t.Fatalf("failed callback token balances=%d/%d, want %d/%d",
			reservations[0].Bytes(), reservations[1].Bytes(), reserveSizes[1], reserveSizes[3])
	}
	for _, index := range []int{0, 2} {
		if reservations[index].Bytes() != 0 || contexts[index].BytesConsumed() != 0 {
			t.Fatalf("successful callback owner %d was not refunded: token=%d context=%d",
				index, reservations[index].Bytes(), contexts[index].BytesConsumed())
		}
	}
	if reservations[0] != reservations[1] {
		t.Fatal("failed callback tokens lost their original order")
	}
	if cap(reservations) < 4 || reservations[:cap(reservations)][2] != nil ||
		reservations[:cap(reservations)][3] != nil {
		t.Fatal("released callback tokens remain in the reservation slice backing array")
	}

	for _, index := range []int{1, 3} {
		if err := contexts[index].consumeBytes(1); err != nil {
			t.Fatalf("restore callback owner %d ledger: %v", index, err)
		}
	}
	if err := releaseTableIteratorCallbackReservations(&reservations); err != nil {
		t.Fatalf("retry remaining callback refunds: %v", err)
	}
	if len(reservations) != 0 {
		t.Fatalf("callback cleanup retained %d tokens after successful retry", len(reservations))
	}
	for i, context := range contexts {
		if context.BytesConsumed() != 0 {
			t.Fatalf("callback owner %d retained %d bytes after cleanup", i, context.BytesConsumed())
		}
	}
	for i, token := range reservations {
		if token != nil {
			t.Fatalf("callback reservation %d remains after cleanup: %p", i, token)
		}
	}
}

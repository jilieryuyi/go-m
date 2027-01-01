package runtime

import (
	"context"
	"errors"
	"testing"
)

type fusionCleanupIterator struct {
	closeErr error
	closeCalls int
	nextCalls int
}

func (it *fusionCleanupIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *fusionCleanupIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

// The source has no retryable cleanup state: every Close reports the same
// historical diagnostic, so the owner must detach it after the first attempt.
func (it *fusionCleanupIterator) tableIteratorCleanupPending() bool { return false }

func TestFusedFilterProjectDistinctCloseReleasesAllPendingState(t *testing.T) {
	closeErr := errors.New("fused source close failed")
	pending := mustRecord(t, RecordField{Name: "payload", Value: ListValue(TextValue("retained"))})
	builders := []struct {
		name string
		build func(TableRowIterator, Value) TableRowIterator
		inspect func(TableRowIterator) (Value, bool, Value, bool, []RecordField, map[string]struct{}, []Value)
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, row Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					pendingProjectionFields: []RecordField{{Name: "payload", Value: row}},
					projectionCursor: 1, predicateCursor: 1,
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}}, fallback: []Value{row},
						pendingRow: row, hasPendingRow: true,
					},
				}
			},
			inspect: func(iterator TableRowIterator) (Value, bool, Value, bool, []RecordField, map[string]struct{}, []Value) {
				it := iterator.(*filterProjectDistinctTableIterator)
				return it.pendingRow, it.hasPendingRow, it.pendingProjected, it.hasProjected, it.pendingProjectionFields, it.distinct.seen, it.distinct.fallback
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, row Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, pendingRow: row, hasPendingRow: true,
					pendingProjected: row, hasProjected: true,
					pendingProjectionFields: []RecordField{{Name: "payload", Value: row}},
					projectionCursor: 1, predicateCursor: 1, pendingProjectCounted: true,
					distinct: distinctTableIterator{
						seen: map[string]struct{}{"key": {}}, fallback: []Value{row},
						pendingRow: row, hasPendingRow: true,
					},
				}
			},
			inspect: func(iterator TableRowIterator) (Value, bool, Value, bool, []RecordField, map[string]struct{}, []Value) {
				it := iterator.(*filterThenProjectDistinctTableIterator)
				return it.pendingRow, it.hasPendingRow, it.pendingProjected, it.hasProjected, it.pendingProjectionFields, it.distinct.seen, it.distinct.fallback
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			inner := &fusionCleanupIterator{closeErr: closeErr}
			iterator := builder.build(inner, pending)
			for attempt := 1; attempt <= 2; attempt++ {
				if err := iterator.Close(); !errors.Is(err, closeErr) {
					t.Fatalf("Close attempt %d = %v, want original close error", attempt, err)
				}
			}
			row, hasRow, projected, hasProjected, fields, seen, fallback := builder.inspect(iterator)
			if row.IsValid() || hasRow || projected.IsValid() || hasProjected {
				t.Fatalf("pending row/projected value survived Close: row=%t/%t projected=%t/%t", row.IsValid(), hasRow, projected.IsValid(), hasProjected)
			}
			if fields != nil || seen != nil || fallback != nil {
				t.Fatalf("retained state survived Close: fields=%v seen=%v fallback=%v", fields, seen, fallback)
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
			}
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
					t.Fatalf("Next after Close attempt %d = (ok=%t, err=%v), want cached close error", attempt, ok, err)
				}
			}
			if inner.nextCalls != 0 {
				t.Fatalf("source Next calls=%d after Close, want 0", inner.nextCalls)
			}
		})
	}
}


func TestTableIteratorCloseCauseComparisonPreservesMultiplicity(t *testing.T) {
	repeated := errors.New("repeated cleanup cause")
	distinct := errors.New("different cleanup cause")

	left := errors.Join(repeated, repeated)
	right := errors.Join(repeated, distinct)
	if sameTableIteratorCloseCauses(left, right) {
		t.Fatal("cause sets with different multiplicities/content compared equal")
	}
	if sameTableIteratorCloseCauses(right, left) {
		t.Fatal("cause comparison must be symmetric")
	}
	if !sameTableIteratorCloseCauses(left, errors.Join(repeated, repeated)) {
		t.Fatal("equivalent repeated cause sets did not compare equal")
	}
}

func TestFusedFilterProjectDistinctClosesSourceAtEOF(t *testing.T) {
	closeErr := errors.New("EOF source close failed")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
			{
			name: "project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
	{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner,
					distinct: distinctTableIterator{seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner,
					distinct: distinctTableIterator{seen: make(map[string]struct{})},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			inner := &fusionCleanupIterator{closeErr: closeErr}
			iterator := builder.build(inner)

			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want cached EOF close error", attempt, ok, err)
				}
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) {
				t.Fatalf("Close after EOF = %v, want original close error", err)
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want exactly once", inner.closeCalls)
			}
		})
	}
}


type scriptedFusionSource struct {
	nextErrors []error
	rows []Value
	nextCalls int
	closeErr error
	closeCalls int
}

func (it *scriptedFusionSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if len(it.nextErrors) > 0 {
		err := it.nextErrors[0]
		it.nextErrors = it.nextErrors[1:]
		if err != nil {
			return Value{}, false, err
		}
	}
	if len(it.rows) == 0 {
		return Value{}, false, nil
	}
	row := it.rows[0]
	it.rows = it.rows[1:]
	return row, true, nil
}

func (it *scriptedFusionSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

// tableIteratorCleanupPending reports that a failed Close leaves nothing to
// retry: the scripted source has already released every resource it owns, so
// the owner must not replay Close on later attempts.
func (it *scriptedFusionSource) tableIteratorCleanupPending() bool { return false }

func fusedLifecycleBuilders() []struct {
	name string
	build func(TableRowIterator) TableRowIterator
} {
	return []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
		},
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: inner}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: inner}
			},
		},
	}
}

func TestFusedDistinctIteratorsCloseAndCachePermanentSourceErrors(t *testing.T) {
	sourceErr := errors.New("permanent source read failure")
	closeErr := errors.New("source cleanup failure")

	for _, builder := range fusedLifecycleBuilders() {
		t.Run(builder.name, func(t *testing.T) {
			source := &scriptedFusionSource{
				nextErrors: []error{sourceErr},
				closeErr: closeErr,
			}
			iterator := builder.build(source)

			for attempt := 1; attempt <= 2; attempt++ {
				_, ok, err := iterator.Next(NewEvaluationContext())
				if ok || !errors.Is(err, sourceErr) || !errors.Is(err, closeErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want cached source and cleanup errors", attempt, ok, err)
				}
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want exactly 1 each", source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) {
				t.Fatalf("Close after terminal source error = %v, want cleanup error", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want 1", source.closeCalls)
			}
		})
	}
}

func TestFusedDistinctIteratorsKeepSourceOpenForTransientReadError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(73)})

	for _, builder := range fusedLifecycleBuilders() {
		t.Run(builder.name, func(t *testing.T) {
			source := &scriptedFusionSource{
				nextErrors: []error{context.Canceled},
				rows: []Value{row},
			}
			iterator := builder.build(source)
			// These lifecycle builders intentionally omit projection metadata for
			// their close-only cases. This test asserts the emitted row's identity,
			// so configure the projected id column explicitly.
			switch it := iterator.(type) {
			case *projectDistinctTableIterator:
				it.names = []string{"id"}
			case *filterProjectDistinctTableIterator:
				it.names = []string{"id"}
			case *filterThenProjectDistinctTableIterator:
				it.names = []string{"id"}
			}

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want transient cancellation", ok, err)
			}
			if source.closeCalls != 0 {
				t.Fatalf("source closed after transient error %d times, want 0", source.closeCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want retained source row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "73" {
				t.Fatalf("retry row id=%v found=%t, want 73", id, found)
			}
			if source.nextCalls != 2 || source.closeCalls != 0 {
				t.Fatalf("source calls after retry Next=%d Close=%d, want 2 and 0", source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("explicit Close: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after explicit cleanup=%d, want 1", source.closeCalls)
			}
		})
	}
}


func TestFilterProjectDistinctResumesAfterCancellationBetweenFilterAndProject(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(84)})
	source := &scriptedFusionSource{rows: []Value{row}}
	base, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := retryTestFunction("cancel-after-filter-commit", func([]Value) (Value, error) {
		predicateCalls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterThenProjectDistinctTableIterator{
		inner: source,
		predicates: []Value{predicate},
		indexes: []int{0},
		names: []string{"id"},
		distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(base, 10, 4096)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after filter commit", ok, err)
	}
	if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after cancellation predicateCalls=%d source Next=%d Close=%d, want 1, 1, 0", predicateCalls, source.nextCalls, source.closeCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(context.Background(), 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want projected row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "84" {
		t.Fatalf("retry row id=%v found=%t, want 84", id, found)
	}
	if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after retry predicateCalls=%d source Next=%d Close=%d, want 1, 1, 0", predicateCalls, source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestProjectFilterDistinctResumesAfterCancellationBetweenFilterAndDistinct(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(85)},
		RecordField{Name: "keep", Value: LogicalValue(true)},
	)
	source := &scriptedFusionSource{rows: []Value{row}}
	base, cancel := context.WithCancel(context.Background())
	predicateCalls := 0
	predicate := retryTestFunction("cancel-after-projection-filter", func([]Value) (Value, error) {
		predicateCalls++
		cancel()
		return LogicalValue(true), nil
	})
	iterator := &filterProjectDistinctTableIterator{
		inner: source,
		names: []string{"id", "keep"},
		predicates: []Value{predicate},
		indexes: []int{0},
		distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(base, 10, 4096)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during distinct key construction", ok, err)
	}
	if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after cancellation predicateCalls=%d source Next=%d Close=%d, want 1, 1, 0", predicateCalls, source.nextCalls, source.closeCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(context.Background(), 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want projected row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "85" {
		t.Fatalf("retry row id=%v found=%t, want 85", id, found)
	}
	if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after retry predicateCalls=%d source Next=%d Close=%d, want 1, 1, 0", predicateCalls, source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestFusedDistinctCompositeKeyRetriesAfterBudgetFailure(t *testing.T) {
	for _, builder := range []struct {
		name string
		build func(TableRowIterator, Value, *TableExecutionStats) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"key"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"key"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
	} {
		t.Run(builder.name, func(t *testing.T) {
			row := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))})
			source := &scriptedFusionSource{rows: []Value{row}}
			stats := newTableExecutionStats()
			predicateCalls := 0
			predicate := retryTestFunction("distinct-budget-keep", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			iterator := builder.build(source, predicate, stats)
			defer iterator.Close()
			// The predicate argument tuple is temporary and refunded before Distinct
			// admission. Leave the index base plus fallback entry one byte over budget.
			budget := tableHashIndexBaseBytes + distinctFallbackEntryBytes - 1
			if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, budget)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first Next = (ok=%t, err=%v), want Distinct fallback budget failure", ok, err)
			}
			if source.nextCalls != 1 || source.closeCalls != 0 || predicateCalls != 1 {
				t.Fatalf("after budget failure source Next=%d Close=%d predicateCalls=%d, want 1, 0, 1", source.nextCalls, source.closeCalls, predicateCalls)
			}
			failedDistinct := stats.Snapshot().Operators["Distinct"]
			if failedDistinct.DistinctHashIndexBytes != 64 || failedDistinct.DistinctFallbackBytes != 0 {
				t.Fatalf("Distinct stats after rejected fallback charge=%+v, want hash=64 fallback=0", failedDistinct)
			}
			got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want retained projected row", ok, err)
			}
			key, found := got.Field("key")
			if !found || key.Kind() != KindList {
				t.Fatalf("retry key=%v found=%t, want list key", key, found)
			}
			if source.nextCalls != 1 || source.closeCalls != 0 || predicateCalls != 1 {
				t.Fatalf("after retry source Next=%d Close=%d predicateCalls=%d, want 1, 0, 1", source.nextCalls, source.closeCalls, predicateCalls)
			}
			retryDistinct := stats.Snapshot().Operators["Distinct"]
			if want := uint64(distinctFallbackEntryBytes); retryDistinct.DistinctHashIndexBytes != uint64(tableHashIndexBaseBytes) || retryDistinct.DistinctFallbackBytes != want {
				t.Fatalf("Distinct stats after retry=%+v, want hash=%d fallback=%d", retryDistinct, tableHashIndexBaseBytes, want)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
			}
		})
	}
}


func TestDistinctHashableKeyResourceAccountingCountsUniqueKeysOnly(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	duplicate := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(22)})
	source := &scriptedFusionSource{rows: []Value{first, duplicate, second}}
	stats := newTableExecutionStats()
	iterator := &distinctTableIterator{
		inner: source,
		keyNames: []string{"id"},
		seen: make(map[string]struct{}),
		stats: stats,
	}
	defer iterator.Close()

	context := NewEvaluationContextWithLimits(nil, 10, 4096)
	var output []Value
	for {
		row, ok, err := iterator.Next(context)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		output = append(output, row)
	}
	if len(output) != 2 {
		t.Fatalf("output rows=%d, want 2", len(output))
	}

	keyOne, hashableOne, err := tableRowKey(first, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashableOne {
		t.Fatalf("first key hashable=%t err=%v", hashableOne, err)
	}
	keyTwo, hashableTwo, err := tableRowKey(second, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashableTwo {
		t.Fatalf("second key hashable=%t err=%v", hashableTwo, err)
	}
	wantBytes := uint64(64 + len(keyOne) + 96 + len(keyTwo) + 96)
	got := stats.Snapshot().Operators["Distinct"]
	if got.DistinctHashIndexBytes != wantBytes || got.DistinctFallbackBytes != 0 {
		t.Fatalf("Distinct resource stats=%+v, want hash=%d fallback=0", got, wantBytes)
	}
	if got.RowsIn != 3 || got.RowsOut != 2 || got.RowsRejected != 1 {
		t.Fatalf("Distinct row stats=%+v, want in=3 out=2 rejected=1", got)
	}
	if source.nextCalls != 4 {
		t.Fatalf("source Next calls=%d, want 4 including EOF", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestDistinctHashableKeyBudgetFailureRetriesWithoutRecharging(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	duplicate := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	source := &scriptedFusionSource{rows: []Value{row, duplicate}}
	stats := newTableExecutionStats()
	iterator := &distinctTableIterator{
		inner: source,
		keyNames: []string{"id"},
		seen: make(map[string]struct{}),
		stats: stats,
	}
	defer iterator.Close()

	firstContext := NewEvaluationContextWithLimits(nil, 10, 128)
	if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want hash-index entry budget failure", ok, err)
	}
	failed := stats.Snapshot().Operators["Distinct"]
	if failed.DistinctHashIndexBytes != 64 || failed.DistinctFallbackBytes != 0 {
		t.Fatalf("stats after failed key charge=%+v, want hash=64 fallback=0", failed)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("source calls after failed charge Next=%d Close=%d, want 1 and 0", source.nextCalls, source.closeCalls)
	}

	key, hashable, err := tableRowKey(row, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("row key hashable=%t err=%v, want hashable key", hashable, err)
	}
	wantBytes := uint64(64 + len(key) + 96)
	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "11" {
		t.Fatalf("retry row id=%v found=%t, want 11", id, found)
	}
	retried := stats.Snapshot().Operators["Distinct"]
	if retried.DistinctHashIndexBytes != wantBytes || retried.DistinctFallbackBytes != 0 {
		t.Fatalf("stats after retry=%+v, want hash=%d fallback=0", retried, wantBytes)
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("source calls after retry Next=%d Close=%d, want 1 and 0", source.nextCalls, source.closeCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096)); ok || err != nil {
		t.Fatalf("duplicate/EOF Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
	final := stats.Snapshot().Operators["Distinct"]
	if final.DistinctHashIndexBytes != wantBytes || final.RowsIn != 2 || final.RowsOut != 1 || final.RowsRejected != 1 {
		t.Fatalf("final Distinct stats=%+v, want hash=%d in=2 out=1 rejected=1", final, wantBytes)
	}
	if source.nextCalls != 3 {
		t.Fatalf("source Next calls=%d, want 3 including EOF", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestDistinctFallbackResourceAccountingCountsUniqueCompositeValuesOnly(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))})
	firstDuplicate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))})
	second := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))})
	secondDuplicate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))})
	source := &scriptedFusionSource{rows: []Value{first, firstDuplicate, second, secondDuplicate}}
	stats := newTableExecutionStats()
	iterator := &distinctTableIterator{
		inner: source,
		keyNames: []string{"key"},
		seen: make(map[string]struct{}),
		stats: stats,
	}
	defer iterator.Close()

	context := NewEvaluationContextWithLimits(nil, 200, 4096)
	var output []Value
	for {
		row, ok, err := iterator.Next(context)
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		if !ok {
			break
		}
		output = append(output, row)
	}
	if len(output) != 2 {
		t.Fatalf("output rows=%d, want 2 unique composite values", len(output))
	}
	got := stats.Snapshot().Operators["Distinct"]
	// Each unique composite value retained by the fallback index is charged
	// distinctFallbackEntryBytes; two unique values therefore cost 2*832.
	if want := uint64(2 * distinctFallbackEntryBytes); got.DistinctHashIndexBytes != uint64(tableHashIndexBaseBytes) || got.DistinctFallbackBytes != want {
		t.Fatalf("Distinct resource stats=%+v, want hash=%d fallback=%d", got, tableHashIndexBaseBytes, want)
	}
	if got.RowsIn != 4 || got.RowsOut != 2 || got.RowsRejected != 2 {
		t.Fatalf("Distinct row stats=%+v, want in=4 out=2 rejected=2", got)
	}
	if got.DistinctFallbackComparisons != 4 {
		t.Fatalf("Distinct fallback comparisons=%d, want 4 (including duplicate checks)", got.DistinctFallbackComparisons)
	}
	if source.nextCalls != 5 {
		t.Fatalf("source Next calls=%d, want 5 including EOF", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}

func TestDistinctFallbackCancellationStopsBeforeNextComparison(t *testing.T) {
	existing := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))})
	candidate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))})
	stats := newTableExecutionStats()
	iterator := distinctTableIterator{
		keyNames: []string{"key"},
		seen: make(map[string]struct{}),
		fallback: []Value{existing},
		stats: stats,
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := iterator.accept(candidate, NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("accept error=%v, want context.Canceled", err)
	}
	if iterator.index != 0 || len(iterator.fallback) != 1 {
		t.Fatalf("Distinct state advanced after cancellation: index=%d fallback=%d", iterator.index, len(iterator.fallback))
	}
	got := stats.Snapshot().Operators["Distinct"]
	if got.DistinctFallbackComparisons != 0 {
		t.Fatalf("comparison count=%d, want 0 because cancellation precedes comparison", got.DistinctFallbackComparisons)
	}
}

func TestProjectDistinctFusionCountsFallbackComparisons(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "payload", Value: NumberFromInt64(10)})
	firstDuplicate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}, RecordField{Name: "payload", Value: NumberFromInt64(20)})
	second := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))}, RecordField{Name: "payload", Value: NumberFromInt64(30)})
	secondDuplicate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))}, RecordField{Name: "payload", Value: NumberFromInt64(40)})
	source := &scriptedFusionSource{rows: []Value{first, firstDuplicate, second, secondDuplicate}}
	stats := newTableExecutionStats()
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"key"},
		distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
		stats: stats,
	}
	defer iterator.Close()

	var output []Value
	for {
		// Fallback equality consumes evaluation rows for each comparison frame,
		// list item, and record field, so the row budget must exceed the byte
		// budget's headroom for this fixture.
		row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 4096))
		if err != nil { t.Fatalf("Next: %v", err) }
		if !ok { break }
		output = append(output, row)
	}
	if len(output) != 2 { t.Fatalf("output rows=%d, want 2", len(output)) }
	for _, row := range output {
		if _, found := row.Field("payload"); found { t.Fatal("projected output retained payload column") }
	}
	got := stats.Snapshot().Operators["Distinct"]
	if got.DistinctFallbackComparisons != 4 {
		t.Fatalf("fused Distinct fallback comparisons=%d, want 4", got.DistinctFallbackComparisons)
	}
	if got.RowsIn != 4 || got.RowsOut != 2 || got.RowsRejected != 2 {
		t.Fatalf("fused Distinct row stats=%+v, want in=4 out=2 rejected=2", got)
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls) }
}

func TestDistinctFallbackBudgetFailureRetriesAfterEarlierEntryCommitted(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))})
	second := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))})
	secondDuplicate := mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))})
	source := &scriptedFusionSource{rows: []Value{first, second, secondDuplicate}}
	stats := newTableExecutionStats()
	iterator := &distinctTableIterator{
		inner: source,
		keyNames: []string{"key"},
		seen: make(map[string]struct{}),
		stats: stats,
	}
	defer iterator.Close()

	// A single retained fallback entry costs distinctFallbackEntryBytes on top of
	// tableHashIndexBaseBytes, so 896 admits exactly one entry before the second
	// reservation (which also needs a valueEqualityPairRetainedBytes frame) fails.
	if firstOutput, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 896)); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want first fallback row", ok, err)
	} else if !firstOutput.IsValid() {
		t.Fatal("first output is invalid")
	}
	if source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after first output source Next=%d Close=%d, want 1 and 0", source.nextCalls, source.closeCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 896)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Next = (ok=%t, err=%v), want second fallback reservation failure", ok, err)
	}
	failed := stats.Snapshot().Operators["Distinct"]
	if want := uint64(distinctFallbackEntryBytes); failed.DistinctHashIndexBytes != uint64(tableHashIndexBaseBytes) || failed.DistinctFallbackBytes != want {
		t.Fatalf("stats after failed second entry=%+v, want hash=%d fallback=%d", failed, tableHashIndexBaseBytes, want)
	}
	if source.nextCalls != 2 || source.closeCalls != 0 {
		t.Fatalf("after failed second entry source Next=%d Close=%d, want 2 and 0", source.nextCalls, source.closeCalls)
	}

	retried, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want retained second row", ok, err)
	}
	if !retried.IsValid() {
		t.Fatal("retried output is invalid")
	}
	afterRetry := stats.Snapshot().Operators["Distinct"]
	if want := uint64(2 * distinctFallbackEntryBytes); afterRetry.DistinctHashIndexBytes != uint64(tableHashIndexBaseBytes) || afterRetry.DistinctFallbackBytes != want {
		t.Fatalf("stats after retry=%+v, want hash=%d fallback=%d", afterRetry, tableHashIndexBaseBytes, want)
	}
	if source.nextCalls != 2 || source.closeCalls != 0 {
		t.Fatalf("after retry source Next=%d Close=%d, want 2 and 0", source.nextCalls, source.closeCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 4096)); ok || err != nil {
		t.Fatalf("duplicate/EOF Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
	final := stats.Snapshot().Operators["Distinct"]
	if want := uint64(2 * distinctFallbackEntryBytes); final.DistinctFallbackBytes != want || final.RowsIn != 3 || final.RowsOut != 2 || final.RowsRejected != 1 {
		t.Fatalf("final Distinct stats=%+v, want fallback=%d in=3 out=2 rejected=1", final, want)
	}
	if final.DistinctFallbackComparisons != 4 {
		t.Fatalf("final fallback comparisons=%d, want 4 including the retried comparison", final.DistinctFallbackComparisons)
	}
	if source.nextCalls != 4 {
		t.Fatalf("source Next calls=%d, want 4 including EOF", source.nextCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}


func TestProjectDistinctResumesProjectionAfterTransientFieldFailure(t *testing.T) {
	base, cancel := context.WithCancel(context.Background())
	firstCalls := 0
	secondCalls := 0
	first := NewThunk(func(*EvaluationContext) (Value, error) {
		firstCalls++
		return NumberFromInt64(11), nil
	})
	second := NewThunk(func(ctx *EvaluationContext) (Value, error) {
		secondCalls++
		if secondCalls == 1 {
			cancel()
			return Value{}, ctx.HostContext().Err()
		}
		return NumberFromInt64(22), nil
	})
	row := Value{kind: KindRecord, lazyFields: []LazyRecordField{
		{Name: "first", Thunk: first},
		{Name: "second", Thunk: second},
	}}
	source := &scriptedFusionSource{rows: []Value{row}}
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"first", "second"},
		distinct: distinctTableIterator{seen: make(map[string]struct{})},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(base, 10, 4096)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient field cancellation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after transient failure first=%d second=%d source Next=%d Close=%d, want 1, 1, 1, 0", firstCalls, secondCalls, source.nextCalls, source.closeCalls)
	}
	if iterator.projectionCursor != 1 || len(iterator.pendingFields) != 1 || !iterator.hasPendingRow {
		t.Fatalf("projection state not retained: cursor=%d fields=%d pending=%t", iterator.projectionCursor, len(iterator.pendingFields), iterator.hasPendingRow)
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(context.Background(), 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want projected row", ok, err)
	}
	for name, want := range map[string]string{"first": "11", "second": "22"} {
		value, found := got.Field(name)
		if !found || value.String() != want {
			t.Fatalf("field %q = %v found=%t, want %s", name, value, found, want)
		}
	}
	if firstCalls != 1 || secondCalls != 2 || source.nextCalls != 1 || source.closeCalls != 0 {
		t.Fatalf("after retry first=%d second=%d source Next=%d Close=%d, want 1, 2, 1, 0", firstCalls, secondCalls, source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
	}
}


func TestProjectDistinctResumesAfterFallbackBudgetFailure(t *testing.T) {
	keyCalls := []int{0, 0, 0}
	makeRow := func(index int, values ...int64) Value {
		thunk := NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls[index]++
			items := make([]Value, len(values))
			for i, value := range values { items[i] = NumberFromInt64(value) }
			return ListValue(items...), nil
		})
		return Value{kind: KindRecord, lazyFields: []LazyRecordField{{Name: "key", Thunk: thunk}}}
	}
	source := &scriptedFusionSource{rows: []Value{
		makeRow(0, 1, 2),
		makeRow(1, 3, 4),
		makeRow(2, 3, 4),
	}}
	stats := newTableExecutionStats()
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"key"},
		distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
		stats: stats,
	}
	defer iterator.Close()

	// 896 = tableHashIndexBaseBytes + one distinctFallbackEntryBytes, which admits
	// exactly the first fallback entry before the second comparison's frame fails.
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 896)); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want first row", ok, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 896)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Next = (ok=%t, err=%v), want fallback budget failure", ok, err)
	}
	if source.nextCalls != 2 || source.closeCalls != 0 || keyCalls[1] != 1 {
		t.Fatalf("after budget failure source Next=%d Close=%d second-key forces=%d, want 2, 0, 1", source.nextCalls, source.closeCalls, keyCalls[1])
	}
	if !iterator.hasPendingRow || !iterator.hasProjected || iterator.distinct.index != 1 || len(iterator.distinct.fallback) != 1 {
		t.Fatalf("state after failure pending=%t projected=%t distinct-index=%d fallback=%d", iterator.hasPendingRow, iterator.hasProjected, iterator.distinct.index, len(iterator.distinct.fallback))
	}

	second, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 4096))
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%t, err=%v), want second unique row", ok, err) }
	if _, found := second.Field("key"); !found { t.Fatal("retried projection missing key field") }
	if source.nextCalls != 2 || keyCalls[1] != 1 || iterator.distinct.index != 2 || len(iterator.distinct.fallback) != 2 {
		t.Fatalf("after retry source Next=%d second-key forces=%d distinct-index=%d fallback=%d, want 2, 1, 2, 2", source.nextCalls, keyCalls[1], iterator.distinct.index, len(iterator.distinct.fallback))
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 4096)); ok || err != nil {
		t.Fatalf("duplicate Next = (ok=%t, err=%v), want duplicate skipped and EOF", ok, err)
	}
	if keyCalls[0] != 1 || keyCalls[1] != 1 || keyCalls[2] != 1 {
		t.Fatalf("key thunk force counts=%v, want [1 1 1]", keyCalls)
	}
	got := stats.Snapshot().Operators["Distinct"]
	if want := uint64(2 * distinctFallbackEntryBytes); got.DistinctFallbackBytes != want || got.DistinctFallbackComparisons != 4 || got.RowsIn != 3 || got.RowsOut != 2 || got.RowsRejected != 1 {
		t.Fatalf("Distinct stats=%+v, want fallback=%d comparisons=4 in=3 out=2 rejected=1", got, want)
	}
	if source.nextCalls != 4 || source.closeCalls != 1 {
		t.Fatalf("final source Next=%d Close=%d, want 4 and 1", source.nextCalls, source.closeCalls)
	}
}


func TestProjectDistinctResumesAfterHashIndexBudgetFailure(t *testing.T) {
	keyCalls := []int{0, 0}
	makeRow := func(index int, value int64) Value {
		thunk := NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls[index]++
			return NumberFromInt64(value), nil
		})
		return Value{kind: KindRecord, lazyFields: []LazyRecordField{{Name: "key", Thunk: thunk}}}
	}
	source := &scriptedFusionSource{rows: []Value{makeRow(0, 101), makeRow(1, 202)}}
	stats := newTableExecutionStats()
	iterator := &projectDistinctTableIterator{
		inner: source,
		names: []string{"key"},
		distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
		stats: stats,
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 180)); err != nil || !ok {
		t.Fatalf("first Next = (ok=%t, err=%v), want first scalar key", ok, err)
	}
	before := stats.Snapshot().Operators["Distinct"].DistinctHashIndexBytes
	if before == 0 { t.Fatal("first scalar key did not reserve hash-index bytes") }

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 180)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Next = (ok=%t, err=%v), want hash-index budget failure", ok, err)
	}
	if !iterator.hasPendingRow || !iterator.hasProjected || iterator.distinct.index != 1 || keyCalls[1] != 1 {
		t.Fatalf("state after failure pending=%t projected=%t distinct-index=%d key-forces=%d", iterator.hasPendingRow, iterator.hasProjected, iterator.distinct.index, keyCalls[1])
	}
	failed := stats.Snapshot().Operators["Distinct"].DistinctHashIndexBytes
	if failed != before { t.Fatalf("hash-index bytes after failed reservation=%d, want unchanged %d", failed, before) }

	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096)); err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want second scalar key", ok, err)
	}
	after := stats.Snapshot().Operators["Distinct"].DistinctHashIndexBytes
	// before includes the one-time tableHashIndexBaseBytes, so the second key adds
	// only the per-entry delta rather than doubling the whole index charge.
	if delta := before - uint64(tableHashIndexBaseBytes); after != before+delta {
		t.Fatalf("hash-index bytes after retry=%d, want %d (%d base plus two %d-byte key entries)", after, before+delta, tableHashIndexBaseBytes, delta)
	}
	if source.nextCalls != 2 || keyCalls[0] != 1 || keyCalls[1] != 1 || iterator.distinct.index != 2 {
		t.Fatalf("after retry source Next=%d key forces=%v distinct-index=%d, want 2, [1 1], 2", source.nextCalls, keyCalls, iterator.distinct.index)
	}
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096)); ok || err != nil {
		t.Fatalf("EOF Next = (ok=%t, err=%v), want clean EOF", ok, err)
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls) }
}


// P7-212 covers transactional Distinct retries after earlier keys have already
// been committed in both fused Filter/Project/Distinct stage orders.
func TestFusedFilterProjectDistinctRetriesHashAndFallbackBudgets(t *testing.T) {
	for _, builder := range []struct {
		name string
		build func(TableRowIterator, Value, *TableExecutionStats) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"key"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value, stats *TableExecutionStats) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"key"},
					predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"key"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
	} {
		for _, keyKind := range []string{"hashable", "fallback"} {
			t.Run(builder.name+"/"+keyKind, func(t *testing.T) {
				keyFor := func(value int64) Value {
					if keyKind == "hashable" {
						return NumberFromInt64(value)
					}
					return ListValue(NumberFromInt64(value), NumberFromInt64(value+1))
				}
				keyCalls := []int{0, 0, 0}
				makeRow := func(index int, value int64) Value {
					thunk := NewThunk(func(*EvaluationContext) (Value, error) {
						keyCalls[index]++
						return keyFor(value), nil
					})
					return Value{kind: KindRecord, lazyFields: []LazyRecordField{{Name: "key", Thunk: thunk}}}
				}
				source := &scriptedFusionSource{rows: []Value{
					makeRow(0, 10), makeRow(1, 20), makeRow(2, 20),
				}}
				stats := newTableExecutionStats()
				predicateCalls := 0
				predicate := retryTestFunction("keep-all-fused-retry", func([]Value) (Value, error) {
					predicateCalls++
					return LogicalValue(true), nil
				})
				iterator := builder.build(source, predicate, stats)
				defer iterator.Close()

				// Predicate argument tuples are refunded at the committed decision boundary,
				// but their callback invocation still needs its temporary peak workspace.
				// Include that transient 384-byte peak while leaving room for exactly one
				// retained Distinct key, not the second key's growth reservation.
				const predicateInvocationPeakBytes int64 = 384
				budget := int64(tableHashIndexBaseBytes) + 101 + predicateInvocationPeakBytes
				if keyKind == "fallback" {
					budget = int64(tableHashIndexBaseBytes) + distinctFallbackEntryBytes + predicateInvocationPeakBytes
				}

				first, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, budget))
				if err != nil || !ok {
					t.Fatalf("first Next = (ok=%t, err=%v), want first unique row", ok, err)
				}
				if key, found := first.Field("key"); !found || key.Kind() == KindInvalid {
					t.Fatalf("first output key=%v found=%t, want projected key", key, found)
				}
				if source.nextCalls != 1 || keyCalls[0] != 1 {
					t.Fatalf("after first row source Next=%d key forces=%v, want 1 and [1 0 0]", source.nextCalls, keyCalls)
				}

				if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, budget)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
					t.Fatalf("second Next = (ok=%t, err=%v), want Distinct reservation failure", ok, err)
				}
				if source.nextCalls != 2 || source.closeCalls != 0 || keyCalls[1] != 1 || predicateCalls != 2 {
					t.Fatalf("after failed reservation source Next=%d Close=%d key forces=%v predicates=%d, want 2, 0, [1 1 0], 2", source.nextCalls, source.closeCalls, keyCalls, predicateCalls)
				}
				failed := stats.Snapshot().Operators["Distinct"]
				if keyKind == "fallback" {
					if want := uint64(distinctFallbackEntryBytes); failed.DistinctHashIndexBytes != uint64(tableHashIndexBaseBytes) || failed.DistinctFallbackBytes != want {
						t.Fatalf("failed fallback stats=%+v, want hash=%d fallback=%d", failed, tableHashIndexBaseBytes, want)
					}
				} else if failed.DistinctHashIndexBytes == 0 || failed.DistinctFallbackBytes != 0 {
					t.Fatalf("failed hash-index stats=%+v, want initialized hash index and no fallback", failed)
				}

				second, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 65536))
				if err != nil || !ok {
					t.Fatalf("retry Next = (ok=%t, err=%v), want retained second unique row", ok, err)
				}
				if key, found := second.Field("key"); !found || key.Kind() == KindInvalid {
					t.Fatalf("retried output key=%v found=%t, want projected key", key, found)
				}
				if source.nextCalls != 2 || keyCalls[1] != 1 || predicateCalls != 2 {
					t.Fatalf("after retry source Next=%d key forces=%v predicates=%d, want 2, [1 1 0], 2", source.nextCalls, keyCalls, predicateCalls)
				}

				third, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 200, 65536))
				if err != nil || ok {
					t.Fatalf("duplicate/EOF Next = (ok=%t, err=%v), want duplicate skipped and EOF", ok, err)
				}
				_ = third
				if keyCalls[2] != 1 || predicateCalls != 3 || source.nextCalls != 4 || source.closeCalls != 1 {
					t.Fatalf("final source Next=%d Close=%d key forces=%v predicates=%d, want 4, 1, [1 1 1], 3", source.nextCalls, source.closeCalls, keyCalls, predicateCalls)
				}
				final := stats.Snapshot().Operators["Distinct"]
				if final.RowsIn != 3 || final.RowsOut != 2 || final.RowsRejected != 1 {
					t.Fatalf("final Distinct stats=%+v, want in=3 out=2 rejected=1", final)
				}
				if keyKind == "fallback" {
					if want := uint64(2 * distinctFallbackEntryBytes); final.DistinctFallbackBytes != want || final.DistinctFallbackComparisons != 4 {
						t.Fatalf("final fallback stats=%+v, want bytes=%d comparisons=4", final, want)
					}
				} else if final.DistinctFallbackBytes != 0 || final.DistinctHashIndexBytes <= failed.DistinctHashIndexBytes {
					t.Fatalf("final hash-index stats=%+v, want increased hash bytes and no fallback", final)
				}
			})
		}
	}
}


// P7-213 verifies that a transient failure in a later Filter predicate does
// not replay predicates that already committed for the current source row.
func TestFusedFilterProjectDistinctResumesAtLaterPredicate(t *testing.T) {
	for _, builder := range []struct {
		name string
		build func(TableRowIterator, []Value, *TableExecutionStats) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicates []Value, stats *TableExecutionStats) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicates []Value, stats *TableExecutionStats) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
	} {
		t.Run(builder.name, func(t *testing.T) {
			row := mustRecord(t,
				RecordField{Name: "id", Value: NumberFromInt64(213)},
				RecordField{Name: "unprojected", Value: TextValue("source-only")},
			)
			source := &scriptedFusionSource{rows: []Value{row}}
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			firstCalls, secondCalls := 0, 0
			first := FunctionValue(&NativeFunction{
				Name: "FirstCommittedPredicate",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func(args []Value) (Value, error) {
					firstCalls++
					id, found := args[0].Field("id")
					if !found || id.String() != "213" {
						t.Fatalf("first predicate row id=%v found=%t, want 213", id, found)
					}
					return LogicalValue(true), nil
				},
			})
			second := FunctionValue(&NativeFunction{
				Name: "TransientSecondPredicate",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func(args []Value) (Value, error) {
					secondCalls++
					if secondCalls == 1 {
						cancel()
						return Value{}, context.Canceled
					}
					id, found := args[0].Field("id")
					if !found || id.String() != "213" {
						t.Fatalf("second predicate row id=%v found=%t, want 213", id, found)
					}
					return LogicalValue(true), nil
				},
			})
			stats := newTableExecutionStats()
			iterator := builder.build(source, []Value{first, second}, stats)
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(base, 10, 4096)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want cancellation in second predicate", ok, err)
			}
			if firstCalls != 1 || secondCalls != 1 || source.nextCalls != 1 || source.closeCalls != 0 {
				t.Fatalf("after cancellation predicates=(%d,%d) source=(%d,%d), want (1,1) and (1,0)", firstCalls, secondCalls, source.nextCalls, source.closeCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContextWithLimits(context.Background(), 10, 4096))
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want row after resuming second predicate", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "213" {
				t.Fatalf("output id=%v found=%t, want 213", id, found)
			}
			if firstCalls != 1 || secondCalls != 2 || source.nextCalls != 1 || source.closeCalls != 0 {
				t.Fatalf("after retry predicates=(%d,%d) source=(%d,%d), want (1,2) and (1,0)", firstCalls, secondCalls, source.nextCalls, source.closeCalls)
			}
			filterStats := stats.Snapshot().Operators["Filter"]
			if filterStats.PredicateEvaluations != 3 || filterStats.RowsIn != 1 || filterStats.RowsOut != 1 {
				t.Fatalf("Filter stats=%+v, want evaluations=3 in=1 out=1", filterStats)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", source.closeCalls)
			}
		})
	}
}


// P7-214 exercises short-circuit rejection and permanent predicate failures
// in both fused Filter/Project/Distinct stage orders.
func TestFusedFilterProjectDistinctShortCircuitAndPermanentErrors(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, []Value, *TableExecutionStats) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicates []Value, stats *TableExecutionStats) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicates []Value, stats *TableExecutionStats) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{}), stats: stats},
					stats: stats,
				}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name+"/short-circuit", func(t *testing.T) {
			rows := []Value{
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
				mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
			}
			source := &scriptedFusionSource{rows: rows}
			firstCalls, secondCalls := 0, 0
			first := FunctionValue(&NativeFunction{
				Name: "RejectFirstRow",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func(args []Value) (Value, error) {
					firstCalls++
					id, _ := args[0].Field("id")
					return LogicalValue(id.String() != "1"), nil
				},
			})
			second := FunctionValue(&NativeFunction{
				Name: "MustNotRunForRejectedRow",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func([]Value) (Value, error) {
					secondCalls++
					return LogicalValue(true), nil
				},
			})
			stats := newTableExecutionStats()
			iterator := builder.build(source, []Value{first, second}, stats)
			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("Next = (ok=%t, err=%v), want second row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "2" {
				t.Fatalf("output id=%v found=%t, want 2", id, found)
			}
			if firstCalls != 2 || secondCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("predicate calls=(%d,%d), source Next=%d, want (2,1), 2", firstCalls, secondCalls, source.nextCalls)
			}
			filter := stats.Snapshot().Operators["Filter"]
			if filter.RowsIn != 2 || filter.RowsRejected != 1 || filter.RowsOut != 1 || filter.PredicateEvaluations != 3 {
				t.Fatalf("Filter stats=%+v, want in=2 rejected=1 out=1 evaluations=3", filter)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
			}
		})

		t.Run(builder.name+"/permanent-error", func(t *testing.T) {
			sourceErr := errors.New("permanent predicate failure")
			cleanupErr := errors.New("independent source cleanup failure")
			row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)})
			source := &scriptedFusionSource{rows: []Value{row}, closeErr: errors.Join(sourceErr, cleanupErr)}
			predicateCalls := 0
			predicate := FunctionValue(&NativeFunction{
				Name: "PermanentFailure",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func([]Value) (Value, error) {
					predicateCalls++
					return Value{}, sourceErr
				},
			})
			stats := newTableExecutionStats()
			iterator := builder.build(source, []Value{predicate}, stats)
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, sourceErr) || !errors.Is(err, cleanupErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want cached predicate and cleanup errors", attempt, ok, err)
				}
			}
			if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("predicate calls=%d source=(%d,%d), want 1 and (1,1)", predicateCalls, source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, cleanupErr) || errors.Is(err, sourceErr) {
				t.Fatalf("Close after terminal error: %v, want only independent cleanup error", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want 1", source.closeCalls)
			}
		})
	}
}


// P7-215 ensures a permanent fused predicate error retains both the primary
// evaluation failure and a secondary source-cleanup failure.
func TestFusedFilterProjectDistinctJoinsPredicateAndCloseErrors(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicate Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner, names: []string{"id"},
					predicates: []Value{predicate}, indexes: []int{0},
				}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			predicateErr := errors.New("predicate evaluation failed")
			closeErr := errors.New("source cleanup failed")
			row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(215)})
			source := &scriptedFusionSource{rows: []Value{row}, closeErr: errors.Join(predicateErr, closeErr)}
			predicateCalls := 0
			predicate := FunctionValue(&NativeFunction{
				Name: "FailAndClose",
				Parameters: []NativeParameter{{Name: "row"}},
				Implementation: func([]Value) (Value, error) {
					predicateCalls++
					return Value{}, predicateErr
				},
			})
			iterator := builder.build(source, predicate)
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok ||
					!errors.Is(err, predicateErr) || !errors.Is(err, closeErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want both predicate and cleanup errors", attempt, ok, err)
				}
			}
			if predicateCalls != 1 || source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("predicate calls=%d source=(%d,%d), want 1 and (1,1)", predicateCalls, source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) || errors.Is(err, predicateErr) {
				t.Fatalf("Close after terminal failure = %v, want only cached cleanup error", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want 1", source.closeCalls)
			}
		})
	}
}


// P7-216 closes both ordinary and fused filter iterators when their source
// reaches EOF, and preserves a source cleanup error across subsequent calls.
func TestFilterIteratorsCloseSourceAtEOF(t *testing.T) {
	closeErr := errors.New("filter source close failed")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "ordinary-filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: LogicalValue(true)}
			},
		},
		{
			name: "fused-filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &fusionCleanupIterator{closeErr: closeErr}
			iterator := builder.build(source)
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want cached EOF cleanup error", attempt, ok, err)
				}
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want exactly 1 each", source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) {
				t.Fatalf("Close after EOF = %v, want original cleanup error", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want 1", source.closeCalls)
			}
		})
	}
}


// P7-217 checks EOF finalization across the remaining fused projection/filter
// wrappers and the generic row-transform wrapper.
func TestProjectionFilterAndTransformIteratorsCloseAtEOF(t *testing.T) {
	closeErr := errors.New("pipeline source close failed")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner}
			},
		},
		{
			name: "filter-project",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner}
			},
		},
		{
			name: "transform",
			build: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{
					inner: inner, label: "test transform",
					transform: func(row Value, _ *EvaluationContext) (Value, error) { return row, nil },
				}
			},
		},
	}
	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &fusionCleanupIterator{closeErr: closeErr}
			iterator := builder.build(source)
			for attempt := 1; attempt <= 2; attempt++ {
				if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, closeErr) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want cached EOF cleanup error", attempt, ok, err)
				}
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want exactly 1 each", source.nextCalls, source.closeCalls)
			}
			if err := iterator.Close(); !errors.Is(err, closeErr) {
				t.Fatalf("Close after EOF = %v, want original cleanup error", err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls after repeated Close=%d, want 1", source.closeCalls)
			}
		})
	}
}

type p102014FusedPendingCloseChild struct {
	calls int
	pending bool
	failuresRemaining int
	failure error
}

func (it *p102014FusedPendingCloseChild) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p102014FusedPendingCloseChild) Close() error {
	it.calls++
	if it.failuresRemaining > 0 {
		it.failuresRemaining--
		return it.failure
	}
	it.pending = false
	return nil
}

func (it *p102014FusedPendingCloseChild) tableIteratorCleanupPending() bool {
	return it.pending
}

// P10-2014: fused Project/Filter/Distinct wrappers must not retain
// attempt-local child Close errors after a later successful cleanup retry.
func TestFusedProjectFilterDistinctClearTransientChildCloseErrors(t *testing.T) {
	failure := errors.New("P10-2014 transient fused child cleanup")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{inner: inner}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{inner: inner}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			child := &p102014FusedPendingCloseChild{
				pending: true,
				failuresRemaining: 2,
				failure: failure,
			}
			iterator := builder.build(child)

			for attempt := 1; attempt <= 2; attempt++ {
				err := iterator.Close()
				if !errors.Is(err, failure) {
					t.Fatalf("Close attempt %d=%v, want transient child failure", attempt, err)
				}
				if child.calls != attempt || !child.pending {
					t.Fatalf("attempt %d child calls=%d pending=%t", attempt, child.calls, child.pending)
				}
				if iterator.(interface{ tableIteratorCleanupPending() bool }).tableIteratorCleanupPending() == false {
					t.Fatalf("attempt %d lost pending child ownership", attempt)
				}
				var cached error
				switch it := iterator.(type) {
				case *filterProjectDistinctTableIterator:
					cached = it.closeErr
				case *filterThenProjectDistinctTableIterator:
					cached = it.closeErr
				}
				if cached != nil {
					t.Fatalf("attempt %d cached retryable child error: %v", attempt, cached)
				}
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("successful cleanup retry=%v, want nil", err)
			}
			if child.calls != 3 || child.pending {
				t.Fatalf("successful retry child calls=%d pending=%t, want 3/false", child.calls, child.pending)
			}
			if iterator.(interface{ tableIteratorCleanupPending() bool }).tableIteratorCleanupPending() {
				t.Fatal("completed fused cleanup still reports pending ownership")
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("idempotent Close=%v, want nil", err)
			}
			if child.calls != 3 {
				t.Fatalf("idempotent Close replayed child callback: calls=%d", child.calls)
			}
		})
	}
}

type p103242ContextualMultiError struct {
	message string
	causes []error
}

func (err *p103242ContextualMultiError) Error() string { return err.message }

func (err *p103242ContextualMultiError) Unwrap() []error { return err.causes }

// P10-3242: only errors.Join aggregates may be split while removing a
// terminal cause. A contextual multi-error must retain its diagnostic wrapper.
func TestRemoveTableIteratorCloseCausePreservesContextualMultiError(t *testing.T) {
	terminalErr := errors.New("predicate terminal failure")
	cleanupErr := errors.New("independent cleanup failure")
	wrapped := &p103242ContextualMultiError{
		message: "source close context: predicate and cleanup failed",
		causes: []error{terminalErr, cleanupErr},
	}

	got := removeTableIteratorCloseCause(wrapped, terminalErr)
	if got != wrapped {
		t.Fatalf("filtered contextual error=%v, want original contextual wrapper", got)
	}
	if !errors.Is(got, terminalErr) || !errors.Is(got, cleanupErr) {
		t.Fatalf("contextual wrapper lost causes: %v", got)
	}
	if got.Error() != wrapped.message {
		t.Fatalf("contextual message=%q, want %q", got.Error(), wrapped.message)
	}
}

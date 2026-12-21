package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestEstimateJoinBuildMemoryMatchesStreamingJoinAccounting(t *testing.T) {
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	)
	got, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	if got.BuildRows != 3 || !got.Hashable || got.CompositeFallbackAt != -1 {
		t.Fatalf("unexpected estimate metadata: %+v", got)
	}
	if got.MaterializedRowRefs != 72 { t.Fatalf("row refs = %d; want 72", got.MaterializedRowRefs) }
	if got.RightMatchTracking != 67 { t.Fatalf("match tracking = %d; want 67", got.RightMatchTracking) }
	if got.HashBucketEntries != 24 { t.Fatalf("bucket entries = %d; want 24", got.HashBucketEntries) }
	if got.HashKeyStorage <= 0 || got.TotalBytes() <= got.MaterializedRowRefs {
		t.Fatalf("missing hash estimate: %+v", got)
	}
}

func TestEstimateJoinBuildMemoryTracksCompositeFallbackSeparately(t *testing.T) {
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(3)}),
	)
	got, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if got.Hashable || got.CompositeFallbackAt != 1 {
		t.Fatalf("fallback metadata = %+v", got)
	}
	if got.HashBucketEntries != 16 { t.Fatalf("bucket entries = %d; want both scalar rows indexed (16)", got.HashBucketEntries) }
	if got.CompositeFallbackRows != 8 { t.Fatalf("composite fallback index bytes = %d; want 8", got.CompositeFallbackRows) }
}

func TestEstimateJoinBuildMemoryRejectsLazyBuildSide(t *testing.T) {
	right, err := NewLazyTable([]TableColumn{{Name:"key"}}, func()(TableRowIterator,error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	if _, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindInner); err == nil {
		t.Fatal("expected lazy build side to be rejected without consuming it")
	}
}

func TestStreamJoinBuildSideByteBudgetBoundaries(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name:"id"}},
		joinTestNumberRow(t, RecordField{Name:"id", Value:NumberFromInt64(1)}))
	right := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(1)}))
	for _, test := range []struct{name string; kind JoinKind; limit int64}{
		{"match bitmap", JoinKindRightOuter, 64},
		{"hash index", JoinKindInner, 64},
	} {
		t.Run(test.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil { t.Fatal(err) }
			_, err = joined.Materialize(NewEvaluationContextWithLimits(nil, 100, test.limit), 0)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("error = %v; want byte limit", err)
			}
		})
	}
}

type cancelAfterFirstJoinRowIterator struct {
	cancel context.CancelFunc
	row Value
	sent bool
}
func (it *cancelAfterFirstJoinRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.sent { return Value{}, false, nil }
	it.sent = true
	row := it.row
	it.cancel()
	return row, true, nil
}
func (it *cancelAfterFirstJoinRowIterator) Close() error { return nil }

func (it *cancelAfterFirstJoinRowIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinHonorsCancellationDuringBuildMaterialization(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name:"id"}},
		joinTestNumberRow(t, RecordField{Name:"id", Value:NumberFromInt64(1)}))
	host, cancel := context.WithCancel(context.Background())
	right, err := NewLazyTable([]TableColumn{{Name:"key"}}, func()(TableRowIterator,error) {
		return &cancelAfterFirstJoinRowIterator{
			cancel: cancel,
			row: joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
		}, nil
	})
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	_, err = joined.Materialize(NewEvaluationContextWithContext(host), 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v; want context.Canceled", err)
	}
}

func TestStreamJoinHonorsCancellationBeforeBuildInitialization(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name:"id"}},
		joinTestNumberRow(t, RecordField{Name:"id", Value:NumberFromInt64(1)}))
	right := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(1)}))
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	host, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err = iterator.Next(NewEvaluationContextWithContext(host))
	if !errors.Is(err, context.Canceled) { t.Fatalf("error = %v; want context.Canceled", err) }
}

// joinOwnedBuildBytes reports the retained build-side state that
// EstimateJoinBuildMemory models. The caller's EvaluationContext additionally
// carries the build-table materialization and the published output rows, so
// comparing BudgetBytes against BytesConsumed would equate two quantities the
// estimate deliberately treats as different.
func joinOwnedBuildBytes(t *testing.T, iterator TableRowIterator) int64 {
	t.Helper()
	return streamJoinOwnedBuildBytes(streamJoinIteratorForTest(t, iterator))
}

func streamJoinOwnedBuildBytes(stream *streamJoinIterator) int64 {
	if stream == nil {
		return 0
	}
	var owned int64
	if stream.indexReservation != nil { owned += stream.indexReservation.Bytes() }
	if stream.matchTrackingReservation != nil { owned += stream.matchTrackingReservation.Bytes() }
	return owned
}

// joinOwnedRetainedBytes reports every reservation the join can refund on
// Close, including the build snapshot and an unpublished output row. Published
// output rows are detached to the caller and are therefore excluded.
func joinOwnedRetainedBytes(t *testing.T, iterator TableRowIterator) int64 {
	t.Helper()
	return streamJoinOwnedRetainedBytes(streamJoinIteratorForTest(t, iterator))
}

func streamJoinOwnedRetainedBytes(stream *streamJoinIterator) int64 {
	if stream == nil {
		return 0
	}
	var owned int64
	for _, reservation := range []*retainedByteReservation{
		stream.indexReservation,
		stream.matchTrackingReservation,
		stream.materializedRightReservation,
		stream.outputReservation,
		stream.fallbackLeftKeyValuesReservation,
	} {
		if reservation != nil { owned += reservation.Bytes() }
	}
	return owned
}

// streamJoinIteratorForTest unwraps the validating iterator chain that
// JoinLazy installs in front of the streaming join.
func streamJoinIteratorForTest(t *testing.T, iterator TableRowIterator) *streamJoinIterator {
	t.Helper()
	for {
		switch current := iterator.(type) {
		case *validatingTableIterator:
			// Close intentionally severs the child reference after attempting
			// cleanup. A closed wrapper with no child has no reachable join
			// iterator left to inspect; post-Close ownership is checked as zero.
			if current.closed && current.inner == nil {
				return nil
			}
			iterator = current.inner
		case *streamJoinIterator:
			return current
		default:
			t.Fatalf("join iterator chain reaches %T, want *streamJoinIterator", iterator)
			return nil
		}
	}
}

// requireJoinCloseRefund checks that Close returned exactly the bytes this join
// still owned. Rows already handed to the caller stay charged, so the residual
// context balance is not expected to reach zero.
// joinPipelineOwnedRetainedBytes includes reservations held by the outer
// validating iterator as well as the streaming join. The wrapper's schema index
// is charged to the same evaluation context and is released by the same Close.
func joinPipelineOwnedRetainedBytes(t *testing.T, iterator TableRowIterator) int64 {
	t.Helper()
	owned := streamJoinOwnedRetainedBytes(streamJoinIteratorForTest(t, iterator))
	for current := iterator; ; {
		switch validating := current.(type) {
		case *validatingTableIterator:
			for _, reservation := range []*retainedByteReservation{
				validating.indexReservation,
				validating.pendingRowReservation,
			} {
				if reservation != nil {
					owned += reservation.Bytes()
				}
			}
			if validating.closed && validating.inner == nil {
				return owned
			}
			current = validating.inner
		case *streamJoinIterator:
			return owned
		default:
			t.Fatalf("join iterator chain reaches %T, want validating or stream join iterator", current)
			return owned
		}
	}
}

// requireJoinCloseRefund checks that Close returned every reservation still
// owned by the complete join iterator pipeline. Rows already handed to the
// caller stay charged, so the residual context balance is not expected to be 0.
func requireJoinCloseRefund(t *testing.T, ctx *EvaluationContext, iterator TableRowIterator) {
	t.Helper()
	owned := joinPipelineOwnedRetainedBytes(t, iterator)
	before := ctx.BytesConsumed()
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if got := joinPipelineOwnedRetainedBytes(t, iterator); got != 0 {
		t.Fatalf("Close retained %d pipeline-owned bytes, want every reservation released", got)
	}
	if got, want := ctx.BytesConsumed(), before-owned; got != want {
		t.Fatalf("bytes after Close = %d, want %d (Close must refund all %d pipeline-owned bytes)", got, want, owned)
	}
}

func TestEstimateJoinBuildMemoryMatchesRuntimeBudgetCharges(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name:"id"}},
		joinTestNumberRow(t, RecordField{Name:"id", Value:NumberFromInt64(1)}))
	right := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name:"key", Value:NumberFromInt64(2)}))
	estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	ctx := NewEvaluationContext()
	if _, _, err := iterator.Next(ctx); err != nil { t.Fatal(err) }
	if got := joinOwnedBuildBytes(t, iterator); got != estimate.BudgetBytes() {
		t.Fatalf("runtime charged %d build bytes; estimate of budget-accounted state is %d (total estimate %+v)", got, estimate.BudgetBytes(), estimate)
	}
}

func TestJoinBuildMemoryEstimateBudgetPreflight(t *testing.T) {
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}))
	estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	need := estimate.BudgetBytes()
	if !estimate.FitsBudget(need) || !estimate.FitsBudget(need+1) {
		t.Fatalf("estimate should fit exact and larger budgets: need=%d estimate=%+v", need, estimate)
	}
	if estimate.FitsBudget(need-1) {
		t.Fatalf("estimate should not fit a budget one byte too small: need=%d", need)
	}
	if err := estimate.CheckBudget(need); err != nil {
		t.Fatalf("exact budget should pass: %v", err)
	}
	if err := estimate.CheckBudget(need-1); !errors.Is(err, ErrJoinBuildMemoryBudget) {
		t.Fatalf("one-byte-short budget error = %v; want ErrJoinBuildMemoryBudget", err)
	}
	if err := estimate.CheckBudget(-1); !errors.Is(err, ErrInvalidJoinBuildMemoryBudget) {
		t.Fatalf("negative budget error = %v; want ErrInvalidJoinBuildMemoryBudget", err)
	}
	if estimate.BudgetBytes()+estimate.MaterializedRowRefs != estimate.TotalBytes() {
		t.Fatalf("total estimate must include uncharged row references: %+v", estimate)
	}
}


func TestEstimateJoinBuildMemoryAccountsMixedIndexes(t *testing.T) {
	right := joinTestTable(t, []TableColumn{{Name:"key"}},
		joinTestNumberRow(t,RecordField{Name:"key",Value:NumberFromInt64(1)}),
		joinTestNumberRow(t,RecordField{Name:"key",Value:ListValue(NumberFromInt64(1))}),
		joinTestNumberRow(t,RecordField{Name:"key",Value:NumberFromInt64(2)}),
	)
	estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if estimate.Hashable { t.Fatal("mixed key build should report that not all keys are hashable") }
	if estimate.HashBucketEntries != 16 || estimate.CompositeFallbackRows != 8 {
		t.Fatalf("mixed index accounting = %+v",estimate)
	}
	if estimate.BudgetBytes() != estimate.HashIndexBase+estimate.HashKeyStorage+24 {
		t.Fatalf("budget does not include both index paths: %+v",estimate)
	}
}


func TestEstimateJoinBuildMemoryIncludesPerKeySliceCapacitySlack(t *testing.T) {
	hashable := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	)
	hashEstimate, err := EstimateJoinBuildMemory(hashable, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if hashEstimate.HashBucketEntries != 24 || hashEstimate.HashBucketCapacitySlack != 8 {
		t.Fatalf("hash bucket capacity accounting = %+v; want 24 entry bytes and 8 slack bytes", hashEstimate)
	}

	fallback := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3))}),
	)
	fallbackEstimate, err := EstimateJoinBuildMemory(fallback, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	if fallbackEstimate.CompositeFallbackRows != 24 || fallbackEstimate.CompositeFallbackCapacitySlack != 8 {
		t.Fatalf("fallback capacity accounting = %+v; want 24 entry bytes and 8 slack bytes", fallbackEstimate)
	}
}

func TestEstimateJoinBuildMemoryMatchesRuntimeCapacityCharges(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}))
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}))
	estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
	if err != nil { t.Fatal(err) }
	iterator, err := joined.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	ctx := NewEvaluationContext()
	if _, _, err := iterator.Next(ctx); err != nil { t.Fatal(err) }
	if got := joinOwnedBuildBytes(t, iterator); got != estimate.BudgetBytes() {
		t.Fatalf("runtime charged %d build bytes; capacity-aware estimate is %d (estimate=%+v)", got, estimate.BudgetBytes(), estimate)
	}
}


func TestJoinMatchTrackingBudgetFormula(t *testing.T) {
	for _, tc := range []struct{ rows int; want int64 }{{0,64},{1,65},{3,67},{128,192}} {
		got, err := tableJoinMatchTrackingBytes(tc.rows)
		if err != nil { t.Fatalf("rows %d: %v", tc.rows, err) }
		if got != tc.want { t.Fatalf("rows %d: bytes=%d want %d", tc.rows, got, tc.want) }
	}
	if _, err := tableJoinMatchTrackingBytes(-1); err == nil { t.Fatal("negative row count must fail") }
	maxInt := int(^uint(0) >> 1)
	maxBytes := uint64(int64(^uint64(0) >> 1) - tableJoinMatchTrackingBaseBytes)
	if uint64(maxInt) > maxBytes {
		if _, err := tableJoinMatchTrackingBytes(maxInt); err == nil { t.Fatal("overflowing row count must fail") }
	} else {
		if _, err := tableJoinMatchTrackingBytes(maxInt); err != nil { t.Fatalf("maximum platform int should fit on this architecture: %v", err) }
	}
}

func TestJoinBuildMemoryEstimateSaturatesPublicTotalsAndRejectsInvalidComponents(t *testing.T) {
	maxInt64 := int64(^uint64(0) >> 1)
	estimate := JoinBuildMemoryEstimate{MaterializedRowRefs: 1, RightMatchTracking: maxInt64, HashIndexBase: 1}
	if got := estimate.BudgetBytes(); got != maxInt64 { t.Fatalf("overflowing budget total=%d, want MaxInt64", got) }
	if got := estimate.TotalBytes(); got != maxInt64 { t.Fatalf("overflowing total=%d, want MaxInt64", got) }
	if estimate.FitsBudget(maxInt64) { t.Fatal("overflowing estimate unexpectedly fits MaxInt64") }
	if err := estimate.CheckBudget(maxInt64); !errors.Is(err, ErrJoinBuildMemoryBudget) { t.Fatalf("overflowing estimate CheckBudget error=%v", err) }
	invalid := JoinBuildMemoryEstimate{HashIndexBase: -1}
	if invalid.FitsBudget(maxInt64) { t.Fatal("negative estimate component unexpectedly fits") }
	if err := invalid.CheckBudget(maxInt64); !errors.Is(err, ErrJoinBuildMemoryBudget) { t.Fatalf("negative estimate CheckBudget error=%v", err) }
	if got, err := checkedJoinEstimateAdd(maxInt64, 1); err == nil || got != 0 { t.Fatalf("checked addition=(%d,%v), want (0,error)", got, err) }
	if got, err := checkedJoinEstimateAdd(12, 30); err != nil || got != 42 { t.Fatalf("checked addition=(%d,%v), want (42,nil)", got, err) }
}


func TestEstimateJoinBuildMemoryMatchesSemiJoinRuntimeReservations(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}))
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(2)}))

	for _, test := range []struct {
		name string
		kind JoinKind
		wantTracking int64
	}{
		{name: "left semi", kind: JoinKindLeftSemi, wantTracking: 0},
		{name: "right semi", kind: JoinKindRightSemi, wantTracking: 66},
	} {
		t.Run(test.name, func(t *testing.T) {
			estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, test.kind)
			if err != nil {
				t.Fatalf("EstimateJoinBuildMemory: %v", err)
			}
			if estimate.RightMatchTracking != test.wantTracking {
				t.Fatalf("match tracking estimate = %d, want %d: %+v",
					estimate.RightMatchTracking, test.wantTracking, estimate)
			}
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, test.kind)
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := joined.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			ctx := NewEvaluationContext()
			// Right Semi Join drains the probe side before its first output, and
			// probe EOF releases the lookup index. Compare the estimate with the
			// index this join owns before that release happens.
			stream := streamJoinIteratorForTest(t, iterator)
			if err := stream.initialize(ctx); err != nil {
				t.Fatalf("initialize: %v", err)
			}
			if got := streamJoinOwnedBuildBytes(stream); got != estimate.BudgetBytes() {
				t.Fatalf("runtime retained %d build bytes; estimate is %d: %+v",
					got, estimate.BudgetBytes(), estimate)
			}
			if _, ok, err := iterator.Next(ctx); err != nil || !ok {
				t.Fatalf("Next = (ok=%v, err=%v), want one semi-join result", ok, err)
			}
			requireJoinCloseRefund(t, ctx, iterator)
		})
	}
}


func TestJoinBuildMemoryEstimateMatchesRuntimeAcrossSliceGrowthBoundaries(t *testing.T) {
	for _, rows := range []int{1, 2, 3, 4, 8, 9, 16, 17, 32, 33, 64, 65, 129} {
		for _, composite := range []bool{false, true} {
			name := "hash"
			if composite { name = "composite-fallback" }
			t.Run(fmt.Sprintf("%s/rows-%d", name, rows), func(t *testing.T) {
				leftValue := NumberFromInt64(7)
				if composite { leftValue = ListValue(NumberFromInt64(7)) }
				left := joinTestTable(t, []TableColumn{{Name: "id"}},
					joinTestNumberRow(t, RecordField{Name: "id", Value: leftValue}))
				rightRows := make([]Value, rows)
				for i := range rightRows {
					key := NumberFromInt64(7)
					if composite { key = ListValue(NumberFromInt64(7)) }
					rightRows[i] = joinTestNumberRow(t, RecordField{Name: "key", Value: key})
				}
				right := joinTestTable(t, []TableColumn{{Name: "key"}}, rightRows...)
				estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindInner)
				if err != nil { t.Fatal(err) }
				joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindInner)
				if err != nil { t.Fatal(err) }
				iterator, err := joined.Iterate()
				if err != nil { t.Fatal(err) }
				ctx := NewEvaluationContext()
				if _, ok, err := iterator.Next(ctx); err != nil || !ok {
					t.Fatalf("Next = (ok=%v, err=%v), want a matching row", ok, err)
				}
				if got := joinOwnedBuildBytes(t, iterator); got != estimate.BudgetBytes() {
					t.Fatalf("runtime charge=%d, estimate=%d, rows=%d composite=%t estimate details=%+v", got, estimate.BudgetBytes(), rows, composite, estimate)
				}
				requireJoinCloseRefund(t, ctx, iterator)
			})
		}
	}
}


func TestJoinBuildEstimateReportsHashCardinalityAcrossDistributions(t *testing.T) {
	for _, scenario := range []struct {
		name string
		rows int
		key func(int) Value
		wantDistinct int
		wantDuplicates int
		wantMaxBucket int
		wantFallback int
	}{
		{name: "high-cardinality", rows: 257, key: func(i int) Value { return NumberFromInt64(int64(i)) }, wantDistinct: 257, wantDuplicates: 0, wantMaxBucket: 1},
		{name: "high-duplication", rows: 257, key: func(i int) Value { return NumberFromInt64(int64(i % 8)) }, wantDistinct: 8, wantDuplicates: 249, wantMaxBucket: 33},
		{name: "single-hot-key-skew", rows: 256, key: func(i int) Value { if i < 230 { return NumberFromInt64(0) }; return NumberFromInt64(int64(i)) }, wantDistinct: 27, wantDuplicates: 229, wantMaxBucket: 230},
		{name: "mixed-hash-and-composite-fallback", rows: 257, key: func(i int) Value {
			if i%4 == 0 { return ListValue(NumberFromInt64(int64(i % 8))) }
			return NumberFromInt64(int64(i % 64))
		}, wantDistinct: 48, wantDuplicates: 144, wantMaxBucket: 4, wantFallback: 65},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			rightRows := make([]Value, scenario.rows)
			for i := range rightRows {
				rightRows[i] = joinTestNumberRow(t, RecordField{Name: "key", Value: scenario.key(i)})
			}
			right := joinTestTable(t, []TableColumn{{Name: "key"}}, rightRows...)
			estimate, err := EstimateJoinBuildMemory(right, []string{"key"}, JoinKindFullOuter)
			if err != nil { t.Fatal(err) }
			if estimate.HashDuplicateRows != scenario.wantDuplicates || estimate.MaxHashBucketRows != scenario.wantMaxBucket {
				t.Fatalf("hash skew duplicates=%d maxBucket=%d, want %d/%d (estimate=%+v)", estimate.HashDuplicateRows, estimate.MaxHashBucketRows, scenario.wantDuplicates, scenario.wantMaxBucket, estimate)
			}
			if estimate.HashDistinctKeys != scenario.wantDistinct {
				t.Fatalf("distinct hash keys=%d, want %d (estimate=%+v)", estimate.HashDistinctKeys, scenario.wantDistinct, estimate)
			}
			if estimate.CompositeFallbackRows != int64(scenario.wantFallback)*tableHashIndexRowSlotBytes {
				t.Fatalf("fallback row bytes=%d, want %d", estimate.CompositeFallbackRows, int64(scenario.wantFallback)*tableHashIndexRowSlotBytes)
			}

			iterator := &streamJoinIterator{right: right, rightKeys: []string{"key"}, kind: JoinKindFullOuter}
			ctx := NewEvaluationContext()
			if err := iterator.initialize(ctx); err != nil { t.Fatalf("initialize: %v", err) }
			var runtimeIndexBytes int64
			if iterator.indexReservation != nil { runtimeIndexBytes += iterator.indexReservation.Bytes() }
			if iterator.matchTrackingReservation != nil { runtimeIndexBytes += iterator.matchTrackingReservation.Bytes() }
			if runtimeIndexBytes != estimate.BudgetBytes() {
				t.Fatalf("runtime index/tracking charge=%d, estimate=%d (estimate=%+v)", runtimeIndexBytes, estimate.BudgetBytes(), estimate)
			}
			if err := iterator.Close(); err != nil { t.Fatal(err) }
			if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after Close=%d, want 0", got) }
		})
	}
}

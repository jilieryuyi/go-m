package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableGroupAccountsRetainedRowsForCompositeKeys(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 383)
	_, err = source.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("expected retained group state to hit byte budget, got %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed Group = %d; want 0 after rolling back snapshot and group working set", got)
	}
}


type normalizedLifecycleGroupIterator struct {
	*lifecycleGroupIterator
}

func (*normalizedLifecycleGroupIterator) tableRowsAlreadyNormalized() {}

type trackedGrowingAccumulator struct {
	retained int64
	adds int
}
func (a *trackedGrowingAccumulator) Add(Value, *EvaluationContext) error {
	a.adds++
	a.retained += 1024
	return nil
}
func (a *trackedGrowingAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(a.adds)), nil
}
func (a *trackedGrowingAccumulator) RetainedBytes() int64 { return a.retained }

func TestGroupIncrementalAccumulatorGrowthBudgetFailureClosesSource(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("same")}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("same")}),
	}
	sourceIterator := &lifecycleGroupIterator{rows: rows}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return &normalizedLifecycleGroupIterator{lifecycleGroupIterator: sourceIterator}, nil
	})
	if err != nil { t.Fatal(err) }
	accumulator := &trackedGrowingAccumulator{}
	// The source advertises that its records are already normalized, so
	// Iterate does not allocate a schema index or per-row normalization
	// staging. Keep the deterministic group/index baseline comfortably below
	// the limit, then make each Add grow by 1024 bytes: the first growth is
	// admitted and the second exceeds the 2048-byte budget regardless of the
	// exact encoded-key length or slice-capacity estimate.
	ctx := NewEvaluationContextWithLimits(nil, 100, 2048)
	result, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "count", NewAccumulator: func() TableAccumulator { return accumulator },
	}}, GroupKindGlobal)
	if result != nil { t.Fatalf("result = %#v, want nil on budget failure", result) }
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupIncremental error = %v, want byte budget error", err)
	}
	if accumulator.adds != 2 || accumulator.RetainedBytes() != 2048 {
		t.Fatalf("accumulator after rejected growth: adds=%d retained=%d, want 2 and 2048", accumulator.adds, accumulator.RetainedBytes())
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("bytes after failed GroupIncremental = %d, want 0 after releasing temporary group state", ctx.BytesConsumed())
	}
	if stats.GroupAccumulatorBytes != 1024 {
		t.Fatalf("accounted accumulator bytes = %d, want 1024", stats.GroupAccumulatorBytes)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly one", sourceIterator.closeCalls)
	}
}

func TestGroupIncrementalInitialAccumulatorBudgetFailureClosesSource(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("same")})
	sourceIterator := &lifecycleGroupIterator{rows: []Value{row}}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	accumulator := &initiallyAllocatedAccumulator{retained: 40}
	ctx := NewEvaluationContextWithLimits(nil, 100, 255)
	_, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "custom", NewAccumulator: func() TableAccumulator { return accumulator },
	}}, GroupKindLocal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupIncremental error = %v, want byte budget error", err)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("bytes after failed initial accumulator reservation = %d, want 0", ctx.BytesConsumed())
	}
	if stats.GroupAccumulatorBytes != 0 {
		t.Fatalf("failed initial accumulator charge recorded %d bytes, want 0", stats.GroupAccumulatorBytes)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly one", sourceIterator.closeCalls)
	}
}

func TestGroupIncrementalPreservesCallerByteBudgetForOutputConstruction(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }

	// Temporary group state must be released before the output table is
	// constructed; the output schema must still obey the caller's byte limit.
	ctx := NewEvaluationContextWithLimits(nil, 10, 100)
	_, err = source.GroupIncremental(ctx, []string{"key"}, nil, GroupKindLocal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("GroupIncremental error = %v, want caller byte-budget limit", err)
	}
	if ctx.BytesConsumed() != 0 {
		t.Fatalf("bytes after failed output construction = %d, want 0 after releasing temporary group state", ctx.BytesConsumed())
	}
}


func TestTableGroupRollsBackTemporaryWorkingSetAfterTransientKeyFailure(t *testing.T) {
	keyCalls := 0
	lazyKey := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("b"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
			lazyKey,
		},
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := source.Group(ctx, []string{"key"}, nil, GroupKindGlobal); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Group error = %v; want transient byte-budget error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed Group = %d; want 0 after releasing temporary input snapshot and working set", got)
	}

	result, err := source.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if err != nil {
		t.Fatalf("same-context Group retry: %v", err)
	}
	if result.RowCount() != 2 {
		t.Fatalf("group count = %d; want 2", result.RowCount())
	}
	if keyCalls != 2 {
		t.Fatalf("lazy key evaluations = %d; want 2", keyCalls)
	}
}


func newBlockingOperatorLazyTable(t *testing.T) *Table {
	t.Helper()
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}, RecordField{Name: "payload", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "payload", Value: TextValue("b")}),
	}
	table, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "number"}, {Name: "payload", TypeName: "text"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil { t.Fatal(err) }
	return table
}

func blockingOperatorValidationBytes(t *testing.T, source *Table) int64 {
	t.Helper()
	probe := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	_, reservation, err := source.materializeWithReservation(probe, 0)
	if err != nil { t.Fatalf("measure %s materialization: %v", source.planOperation, err) }
	reservation.Release()
	// NewLazyTable's validating iterator normalizes each yielded record. Those
	// record-construction charges are separate from the detachable snapshot
	// reservation and are intentionally isolated from the lifetime assertion.
	return probe.BytesConsumed()
}

func assertOnlyOutputTableBudget(t *testing.T, context *EvaluationContext, source, result *Table, operation string) {
	t.Helper()
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild %s output budget: %v", operation, err)
	}
	want := expected.BytesConsumed() + blockingOperatorValidationBytes(t, source)
	if got := context.BytesConsumed(); got != want {
		t.Fatalf("%s retained bytes = %d; want output plus row-validation charges %d", operation, got, want)
	}
}

func TestTableGroupReleasesTemporaryInputSnapshotAfterSuccess(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.Group(ctx, []string{"key"}, nil, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	assertOnlyOutputTableBudget(t, ctx, source, result, "Group")
}


func TestGroupIncrementalReleasesTemporaryStateAfterSuccessAndPreservesStats(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild GroupIncremental output budget: %v", err)
	}
	if got, want := ctx.BytesConsumed(), expected.BytesConsumed(); got != want {
		t.Fatalf("GroupIncremental retained bytes = %d; want output-only budget %d", got, want)
	}
	if stats.GroupRetainedBytes == 0 || stats.GroupHashIndexBytes == 0 {
		t.Fatalf("temporary resource statistics were lost after release: %#v", stats)
	}
	if stats.Groups != 2 || stats.AccumulatorAdds != 3 || stats.AggregationCalls != 2 {
		t.Fatalf("unexpected GroupIncremental counters after release: %#v", stats)
	}
}


type failingLifecycleAccumulator struct {
	failOnResult bool
}
func (a *failingLifecycleAccumulator) Add(Value, *EvaluationContext) error {
	if !a.failOnResult { return errors.New("accumulator add failed") }
	return nil
}
func (a *failingLifecycleAccumulator) Result(*EvaluationContext) (Value, error) {
	if a.failOnResult { return Value{}, errors.New("accumulator result failed") }
	return NumberFromInt64(1), nil
}

func TestGroupIncrementalReleasesWorkingSetAfterAccumulatorCallbackErrors(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	for _, failOnResult := range []bool{false, true} {
		ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
		_, _, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
			Name:"value", NewAccumulator:func() TableAccumulator {
				return &failingLifecycleAccumulator{failOnResult:failOnResult}
			},
		}}, GroupKindGlobal)
		if err == nil { t.Fatalf("failOnResult=%v: expected accumulator callback error", failOnResult) }
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("failOnResult=%v: bytes after callback error = %d, want 0", failOnResult, got)
		}
	}
}

func TestGroupIncrementalReleasesWorkingSetAfterCancellation(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)
	_, _, err = source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if !errors.Is(err, context.Canceled) { t.Fatalf("GroupIncremental error = %v, want context.Canceled", err) }
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cancellation = %d, want 0", got)
	}
}


func TestGroupIncrementalReservesOwnershipMetadataBeforeFactory(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "key", TypeName: "text"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("only")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	descriptorBytes, err := incrementalGroupDescriptorBytes(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	_, slackBytes := tableSliceGrowthSlack(0, 1, tableGroupStateSlotBytes)
	groupBytes, err := addIncrementalGroupReservationBytes(descriptorBytes, tableGroupStateSlotBytes)
	if err != nil {
		t.Fatal(err)
	}
	groupBytes, err = addIncrementalGroupReservationBytes(groupBytes, slackBytes)
	if err != nil {
		t.Fatal(err)
	}
	ownershipBytes, err := incrementalAccumulatorOwnershipBytes(1)
	if err != nil {
		t.Fatal(err)
	}
	totalBytes, err := addIncrementalGroupReservationBytes(groupBytes, ownershipBytes)
	if err != nil {
		t.Fatal(err)
	}

	factoryCalls := 0
	ctx := NewEvaluationContextWithLimits(nil, 100, totalBytes-1)
	result, _, gotErr := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator {
			factoryCalls++
			return &trackedGrowingAccumulator{}
		},
	}}, GroupKindLocal)
	if result != nil {
		t.Fatalf("result=%#v, want nil after ownership metadata budget rejection", result)
	}
	if !errors.Is(gotErr, ErrEvaluationByteLimit) {
		t.Fatalf("error=%v, want byte-budget rejection", gotErr)
	}
	if factoryCalls != 0 {
		t.Fatalf("factory calls=%d, want zero before ownership metadata is admitted", factoryCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after rejected reservation=%d, want 0", got)
	}
}

func TestTableGroupCachedAggregationRetryDoesNotRetainUnusedSubtable(t *testing.T) {
	materialized, err := NewTable(
		[]TableColumn{{Name: "key", TypeName: "text"}, {Name: "payload", TypeName: "text"}},
		[]Value{mustRecord(t,
			RecordField{Name: "key", Value: TextValue("group")},
			RecordField{Name: "payload", Value: TextValue("retained input payload")},
		)},
	)
	if err != nil {
		t.Fatal(err)
	}

	callbackCalls := 0
	aggregation := TableAggregation{
		Name: "total",
		Function: FunctionValue(&NativeFunction{
			Name:       "MustNotRunForCachedAggregation",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				callbackCalls++
				return Value{}, errors.New("cached aggregation callback unexpectedly ran")
			},
		}),
	}
	completed := map[tableGroupAggregationResultKey]Value{
		{groupIndex: 0, aggregationIndex: 0}: NumberFromInt64(42),
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := materialized.groupMaterializedWithStatsAndResume(
		ctx, materialized, []string{"key"}, []TableAggregation{aggregation},
		GroupKindGlobal, nil, completed,
	)
	if err != nil {
		t.Fatalf("cached Group retry: %v", err)
	}
	if callbackCalls != 0 {
		t.Fatalf("aggregation callback calls = %d, want 0 for a cache hit", callbackCalls)
	}
	if result == nil || result.RowCount() != 1 {
		t.Fatalf("cached Group result = %#v, want one output row", result)
	}
	value, found := result.rows[0].Field("total")
	if !found || value.String() != "42" {
		t.Fatalf("cached aggregation value = %v, found=%t, want 42", value, found)
	}

	// The group working set is temporary and the input snapshot is supplied by
	// the caller. With every aggregation cached, the only retained allocation
	// charged to this context should be the published output table. Rebuilding
	// the unused per-group input subtable would leave an additional detached
	// schema/row reservation here.
	wantContext := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, wantContext); err != nil {
		t.Fatalf("measure output table reservation: %v", err)
	}
	if got, want := ctx.BytesConsumed(), wantContext.BytesConsumed(); got != want {
		t.Fatalf("cached Group retry retained bytes = %d, want output-only bytes %d", got, want)
	}
}

package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

type testCountAccumulator struct { count int64 }
func (a *testCountAccumulator) Add(Value, *EvaluationContext) error { a.count++; return nil }
func (a *testCountAccumulator) Result(*EvaluationContext) (Value, error) { return NumberFromInt64(a.count), nil }

func TestGroupIncrementalGlobalAndLocal(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(3)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(5)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("B")}, RecordField{Name:"score", Value:NumberFromInt64(7)}),
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}, RecordField{Name:"score", Value:NumberFromInt64(11)}),
	})
	if err != nil { t.Fatal(err) }
	aggregations := []IncrementalTableAggregation{{Name:"count", TypeName:"number", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} }}}

	global, err := source.GroupIncremental(NewEvaluationContext(), []string{"team"}, aggregations, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if global.RowCount() != 2 { t.Fatalf("global groups = %d", global.RowCount()) }
	for i, want := range []string{"3", "1"} {
		value, _ := global.rows[i].Field("count")
		if value.String() != want { t.Fatalf("global count[%d] = %s, want %s", i, value, want) }
	}

	local, err := source.GroupIncremental(NewEvaluationContext(), []string{"team"}, aggregations, GroupKindLocal)
	if err != nil { t.Fatal(err) }
	if local.RowCount() != 3 { t.Fatalf("local groups = %d, want 3", local.RowCount()) }
}

func TestGroupIncrementalCompositeKeyFallback(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name:"key", Value:ListValue(NumberFromInt64(2))}),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 2 { t.Fatalf("groups = %d, want 2", result.RowCount()) }
	count, _ := result.rows[0].Field("count")
	if count.String() != "2" { t.Fatalf("first group count = %s", count) }
}

func TestGroupIncrementalConsumesLazySourceOnce(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	}
	source, err := NewLazyTable([]TableColumn{{Name:"key", TypeName:"text"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if opened != 1 { t.Fatalf("source opened %d times, want 1", opened) }
	count, _ := result.rows[0].Field("count")
	if count.String() != "2" { t.Fatalf("count = %s", count) }
}

func TestGroupIncrementalHonorsRowBudget(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	ctx := NewEvaluationContextWithRowLimit(nil, 1)
	_, err = source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if !errors.Is(err, ErrEvaluationRowLimit) { t.Fatalf("row budget error = %v", err) }
}

func TestGroupIncrementalRejectsInvalidFactory(t *testing.T) {
	source, _ := TableFromRecords([]Value{mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})})
	_, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{Name:"bad"}}, GroupKindGlobal)
	if err == nil { t.Fatal("expected missing factory error") }
}

func TestGroupIncrementalMixedScalarAndCompositeKeysKeepSeparateIndexes(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "count", NewAccumulator: func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 3 { t.Fatalf("groups = %d, want 3", result.RowCount()) }
	want := []string{"2", "2", "1"}
	for i, expected := range want {
		value, _ := result.rows[i].Field("count")
		if value.String() != expected { t.Fatalf("group %d count = %s, want %s", i, value, expected) }
	}
}

func TestGroupIncrementalWithStatsReportsAccumulatorAndIndexCosts(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key",Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key",Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key",Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	result, stats, err := source.GroupIncrementalWithStats(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"count", NewAccumulator:func() TableAccumulator { return &testMemoryAccumulator{} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if result.RowCount()!=2 { t.Fatalf("groups=%d want 2",result.RowCount()) }
	if stats.RowsIn!=3 || stats.GroupRows!=3 || stats.Groups!=2 || stats.RowsOut!=2 {
		t.Fatalf("incremental group counters=%#v",stats)
	}
	if stats.AccumulatorAdds!=3 || stats.AggregationCalls!=2 {
		t.Fatalf("accumulator counters=%#v",stats)
	}
	if stats.GroupRetainedBytes!=448 || stats.GroupHashIndexBytes<=64 {
		t.Fatalf("group memory counters=%#v (two group descriptors and state-slice slots)",stats)
	}
	if stats.GroupAccumulatorBytes!=48 { t.Fatalf("accumulator memory=%d want 48",stats.GroupAccumulatorBytes) }
	if stats.ElapsedNanoseconds==0 { t.Fatal("elapsed time not recorded") }
}

type testMemoryAccumulator struct { count int64; retained int64 }
func (a *testMemoryAccumulator) Add(Value,*EvaluationContext) error { a.count++; a.retained+=16; return nil }
func (a *testMemoryAccumulator) Result(*EvaluationContext)(Value,error) { return NumberFromInt64(a.count),nil }
func (a *testMemoryAccumulator) RetainedBytes() int64 { return a.retained }

func TestGroupIncrementalPropagatesSourceCloseError(t *testing.T) {
	closeFailure := errors.New("source close failed")
	source, err := NewLazyTable([]TableColumn{{Name:"key"}}, func() (TableRowIterator,error) {
		return &groupCloseErrorIterator{closeErr:closeFailure}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, nil, GroupKindGlobal)
	if !errors.Is(err, closeFailure) { t.Fatalf("error=%v, want source close failure",err) }
	if result != nil { t.Fatalf("result=%#v, want nil when source cleanup fails", result) }
}

type groupCloseErrorIterator struct { closed bool; closeErr error }
func (it *groupCloseErrorIterator) Next(*EvaluationContext)(Value,bool,error) {
	return Value{},false,nil
}
func (it *groupCloseErrorIterator) Close() error {
	if it.closed { return nil }
	it.closed=true
	return it.closeErr
}

func (it *groupCloseErrorIterator) tableIteratorCleanupPending() bool { return false }


type lifecycleGroupIterator struct {
	rows []Value
	index int
	readErr error
	closeErr error
	closeCalls int
}

func (it *lifecycleGroupIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index < len(it.rows) {
		row := it.rows[it.index]
		it.index++
		return row, true, nil
	}
	if it.readErr != nil { return Value{}, false, it.readErr }
	return Value{}, false, nil
}

func (it *lifecycleGroupIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *lifecycleGroupIterator) tableIteratorCleanupPending() bool { return false }

type failingGroupAccumulator struct { addErr, resultErr error }
func (a *failingGroupAccumulator) Add(Value, *EvaluationContext) error { return a.addErr }
func (a *failingGroupAccumulator) Result(*EvaluationContext) (Value, error) {
	if a.resultErr != nil { return Value{}, a.resultErr }
	return NumberFromInt64(1), nil
}

func TestGroupIncrementalClosesSourceOnReadAndAccumulatorFailures(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})
	readFailure := errors.New("incremental source read failed")
	closeFailure := errors.New("incremental source close failed")
	cases := []struct {
		name string
		source *lifecycleGroupIterator
		aggregations []IncrementalTableAggregation
		want []error
	}{
		{
			name:"source read failure",
			source:&lifecycleGroupIterator{rows:[]Value{row}, readErr:readFailure, closeErr:closeFailure},
			want:[]error{readFailure, closeFailure},
		},
		{
			name:"accumulator Add failure",
			source:&lifecycleGroupIterator{rows:[]Value{row}, closeErr:closeFailure},
			aggregations:[]IncrementalTableAggregation{{Name:"broken", NewAccumulator:func() TableAccumulator {
				return &failingGroupAccumulator{addErr:readFailure}
			}}},
			want:[]error{readFailure, closeFailure},
		},
		{
			name:"accumulator Result failure",
			source:&lifecycleGroupIterator{rows:[]Value{row}},
			aggregations:[]IncrementalTableAggregation{{Name:"broken", NewAccumulator:func() TableAccumulator {
				return &failingGroupAccumulator{resultErr:readFailure}
			}}},
			want:[]error{readFailure},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source, err := NewLazyTable([]TableColumn{{Name:"key"}}, func() (TableRowIterator, error) {
				return tc.source, nil
			})
			if err != nil { t.Fatal(err) }
			_, err = source.GroupIncremental(NewEvaluationContext(), []string{"key"}, tc.aggregations, GroupKindGlobal)
			for _, want := range tc.want {
				if !errors.Is(err, want) { t.Fatalf("error %v does not preserve %v", err, want) }
			}
			if tc.source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", tc.source.closeCalls) }
		})
	}
}

func TestGroupIncrementalClosesSourceOnCancellationAndBudgetFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name:"key", Value:TextValue("x")})
	for _, tc := range []struct {
		name string
		context func() *EvaluationContext
		want error
	}{
		{
			name:"cancellation",
			context:func() *EvaluationContext {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return NewEvaluationContextWithContext(ctx)
			},
			want:context.Canceled,
		},
		{
			name:"row budget",
			context:func() *EvaluationContext { return NewEvaluationContextWithRowLimit(nil, 1) },
			want:ErrEvaluationRowLimit,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []Value{row}
			if tc.name == "row budget" {
				rows = append(rows, mustRecord(t, RecordField{Name:"key", Value:TextValue("y")}))
			}
			sourceIterator := &lifecycleGroupIterator{rows:rows}
			source, err := NewLazyTable([]TableColumn{{Name:"key"}}, func() (TableRowIterator, error) {
				return sourceIterator, nil
			})
			if err != nil { t.Fatal(err) }
			_, err = source.GroupIncremental(tc.context(), []string{"key"}, nil, GroupKindLocal)
			if !errors.Is(err, tc.want) { t.Fatalf("error=%v, want %v", err, tc.want) }
			if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", sourceIterator.closeCalls) }
		})
	}
}


type initiallyAllocatedAccumulator struct { retained int64 }
func (a *initiallyAllocatedAccumulator) Add(Value, *EvaluationContext) error { return nil }
func (a *initiallyAllocatedAccumulator) Result(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }
func (a *initiallyAllocatedAccumulator) RetainedBytes() int64 { return a.retained }

func TestGroupIncrementalAccountsAccumulatorFactoryState(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	_, stats, err := source.GroupIncrementalWithStats(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"custom", NewAccumulator:func() TableAccumulator { return &initiallyAllocatedAccumulator{retained:40} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if stats.GroupAccumulatorBytes != 40 {
		t.Fatalf("initial accumulator bytes=%d, want 40", stats.GroupAccumulatorBytes)
	}
}

func TestGroupIncrementalRejectsNegativeInitialAccumulatorMemory(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	_, err = source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"invalid", NewAccumulator:func() TableAccumulator { return &initiallyAllocatedAccumulator{retained:-1} },
	}}, GroupKindGlobal)
	if err == nil { t.Fatal("expected negative initial retained-byte estimate to fail") }
}


type structuralTableAggregationAccumulator struct {
	number semantic.Type
}

func (a *structuralTableAggregationAccumulator) Add(Value, *EvaluationContext) error { return nil }
func (a *structuralTableAggregationAccumulator) Result(*EvaluationContext) (Value, error) {
	record, err := RecordValue(RecordField{Name:"value", Value:NumberFromInt64(1)})
	if err != nil { return Value{}, err }
	inner, err := NewTable(
		[]TableColumn{{Name:"value", TypeName:a.number.String(), Type:&a.number}},
		[]Value{record},
	)
	if err != nil { return Value{}, err }
	return TableValue(inner), nil
}

func TestGroupIncrementalPreservesStructuralAggregationType(t *testing.T) {
	number := semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}
	rowType := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{{Name:"value", Type:number}}}
	nestedTableType := semantic.Type{Kind:semantic.TypeTable, Row:&rowType}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"team", Value:TextValue("A")}),
	})
	if err != nil { t.Fatal(err) }
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"team"}, []IncrementalTableAggregation{{
		Name:"summary",
		Type:&nestedTableType,
		NewAccumulator:func() TableAccumulator { return &structuralTableAggregationAccumulator{number:number} },
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	columns := result.Columns()
	index := tableColumnIndex(columns, "summary")
	if index < 0 || columns[index].Type == nil {
		t.Fatalf("missing structural aggregation type: %#v", columns)
	}
	if columns[index].Type.String() != nestedTableType.String() || columns[index].TypeName != nestedTableType.String() {
		t.Fatalf("aggregation schema = %#v, want %s", columns[index], nestedTableType.String())
	}
}


type lifecycleTestAccumulator struct {
	addErr error
	resultErr error
	closeErr error
	closeCalls *int
}
func (a *lifecycleTestAccumulator) Add(Value, *EvaluationContext) error { return a.addErr }
func (a *lifecycleTestAccumulator) Result(*EvaluationContext) (Value, error) {
	if a.resultErr != nil { return Value{}, a.resultErr }
	return NumberFromInt64(1), nil
}
func (a *lifecycleTestAccumulator) Close() error {
	(*a.closeCalls)++
	return a.closeErr
}

func TestGroupIncrementalClosesAccumulatorsAfterSuccess(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	closeCalls := 0
	_, err = source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator {
			return &lifecycleTestAccumulator{closeCalls:&closeCalls}
		},
	}}, GroupKindLocal)
	if err != nil { t.Fatal(err) }
	if closeCalls != 2 { t.Fatalf("Close calls=%d, want one for each of two group accumulators", closeCalls) }
}

func TestGroupIncrementalClosesAccumulatorsAfterAddAndResultErrors(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	for _, failAt := range []string{"add", "result"} {
		t.Run(failAt, func(t *testing.T) {
			closeCalls := 0
			aggregation := IncrementalTableAggregation{
				Name:"value",
				NewAccumulator:func() TableAccumulator {
					acc := &lifecycleTestAccumulator{closeCalls:&closeCalls}
					if failAt == "add" { acc.addErr = errors.New("add failed") } else { acc.resultErr = errors.New("result failed") }
					return acc
				},
			}
			_, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{aggregation}, GroupKindLocal)
			if err == nil { t.Fatal("expected accumulator callback error") }
			if closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", closeCalls) }
		})
	}
}

func TestGroupIncrementalCloseErrorIsReturned(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	closeErr := errors.New("close failed")
	closeCalls := 0
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator {
			return &lifecycleTestAccumulator{closeErr:closeErr, closeCalls:&closeCalls}
		},
	}}, GroupKindLocal)
	if !errors.Is(err, closeErr) { t.Fatalf("error=%v, want wrapped close error", err) }
	if result != nil { t.Fatalf("result=%#v, want nil when accumulator cleanup fails", result) }
	if closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", closeCalls) }
}


type declaredMemoryAccumulator struct {
	retained int64
	closeCalls *int
}
func (a *declaredMemoryAccumulator) Add(Value, *EvaluationContext) error { return nil }
func (a *declaredMemoryAccumulator) Result(*EvaluationContext) (Value, error) { return NumberFromInt64(1), nil }
func (a *declaredMemoryAccumulator) RetainedBytes() int64 { return a.retained }
func (a *declaredMemoryAccumulator) Close() error {
	if a.closeCalls != nil { (*a.closeCalls)++ }
	return nil
}

func TestGroupIncrementalReservesDeclaredAccumulatorBytesBeforeFactory(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	factoryCalls := 0
	ctx := NewEvaluationContextWithLimits(nil, 100, 199)
	_, stats, err := source.GroupIncrementalWithStats(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"custom",
		InitialRetainedBytes:40,
		NewAccumulator:func() TableAccumulator {
			factoryCalls++
			return &declaredMemoryAccumulator{retained:40}
		},
	}}, GroupKindLocal)
	if !errors.Is(err, ErrEvaluationByteLimit) { t.Fatalf("error=%v, want byte-budget error", err) }
	if factoryCalls != 0 { t.Fatalf("factory calls=%d, want zero before reservation succeeds", factoryCalls) }
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after rejected admission=%d, want 0", got) }
	if stats.GroupAccumulatorBytes != 0 { t.Fatalf("accumulator stats=%d, want 0", stats.GroupAccumulatorBytes) }
}

func TestGroupIncrementalDeclaredAccumulatorReservationAndLegacyAccounting(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("b")}),
	})
	if err != nil { t.Fatal(err) }
	_, stats, err := source.GroupIncrementalWithStats(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"declared",
		InitialRetainedBytes:40,
		NewAccumulator:func() TableAccumulator { return &declaredMemoryAccumulator{retained:32} },
	}, {
		Name:"legacy",
		NewAccumulator:func() TableAccumulator { return &initiallyAllocatedAccumulator{retained:24} },
	}}, GroupKindLocal)
	if err != nil { t.Fatal(err) }
	if stats.GroupAccumulatorBytes != 128 {
		t.Fatalf("initial accumulator bytes=%d, want two groups each reserving declared 40 plus legacy 24", stats.GroupAccumulatorBytes)
	}
}

func TestGroupIncrementalRejectsAccumulatorExceedingDeclaredInitialBytesAndClosesIt(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	closeCalls := 0
	_, err = source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name:"underdeclared",
		InitialRetainedBytes:40,
		NewAccumulator:func() TableAccumulator {
			return &declaredMemoryAccumulator{retained:41, closeCalls:&closeCalls}
		},
	}}, GroupKindLocal)
	if err == nil { t.Fatal("expected initial retained bytes to exceed declaration") }
	if closeCalls != 1 { t.Fatalf("Close calls=%d, want 1 after declaration mismatch", closeCalls) }
}


func TestIncrementalGroupReservationArithmeticChecksOverflow(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	if _, err := incrementalGroupDescriptorBytes(maxInt, 0); err == nil {
		t.Fatal("oversized group key descriptor unexpectedly succeeded")
	}
	if _, err := incrementalGroupDescriptorBytes(1, maxInt); err == nil {
		t.Fatal("oversized aggregation descriptor unexpectedly succeeded")
	}
	if got, err := incrementalGroupDescriptorBytes(2, 3); err != nil || got != 64+2*24+3*64 {
		t.Fatalf("descriptor bytes = %d, err = %v", got, err)
	}
	maxInt64 := int64(^uint64(0) >> 1)
	if _, err := addIncrementalGroupReservationBytes(maxInt64, 1); err == nil {
		t.Fatal("overflowing group reservation sum unexpectedly succeeded")
	}
	if got, err := addIncrementalGroupReservationBytes(12, 30); err != nil || got != 42 {
		t.Fatalf("reservation sum = %d, err = %v", got, err)
	}
}


type shrinkingGroupAccumulator struct {
	retained int64
	addBudget []int64
}
func (a *shrinkingGroupAccumulator) Add(_ Value, context *EvaluationContext) error {
	a.addBudget = append(a.addBudget, context.BytesConsumed())
	switch len(a.addBudget) {
	case 1: a.retained = 128
	case 2: a.retained = 16
	}
	return nil
}
func (a *shrinkingGroupAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(int64(len(a.addBudget))), nil
}
func (a *shrinkingGroupAccumulator) RetainedBytes() int64 { return a.retained }

func TestGroupIncrementalRefundsAccumulatorMemoryShrinkage(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("same")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("same")}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("same")}),
	}
	source, err := TableFromRecords(rows)
	if err != nil { t.Fatal(err) }
	var accumulator *shrinkingGroupAccumulator
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.GroupIncremental(ctx, []string{"key"}, []IncrementalTableAggregation{{
		Name:"count",
		NewAccumulator:func() TableAccumulator {
			accumulator = &shrinkingGroupAccumulator{}
			return accumulator
		},
	}}, GroupKindGlobal)
	if err != nil { t.Fatal(err) }
	if result.RowCount() != 1 { t.Fatalf("result rows=%d, want 1", result.RowCount()) }
	if len(accumulator.addBudget) != 3 { t.Fatalf("Add calls=%d, want 3", len(accumulator.addBudget)) }
	if got := accumulator.addBudget[1]-accumulator.addBudget[2]; got != 112 {
		t.Fatalf("budget refunded between second and third Add = %d, want 112", got)
	}
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild GroupIncremental output budget: %v", err)
	}
	if got, want := ctx.BytesConsumed(), expected.BytesConsumed(); got != want {
		t.Fatalf("GroupIncremental retained bytes=%d, want output-only budget %d", got, want)
	}
}


func TestGroupIncrementalPreservesResultAndAccumulatorCloseErrors(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	resultErr := errors.New("result callback failed")
	closeErr := errors.New("accumulator close failed")
	closeCalls := 0
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "value",
		NewAccumulator: func() TableAccumulator {
			return &lifecycleTestAccumulator{
				resultErr: resultErr,
				closeErr: closeErr,
				closeCalls: &closeCalls,
			}
		},
	}}, GroupKindLocal)
	if !errors.Is(err, resultErr) {
		t.Fatalf("GroupIncremental error=%v, want Result callback error", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("GroupIncremental error=%v, want accumulator Close error too", err)
	}
	if result != nil {
		t.Fatalf("result=%#v, want nil when Result and Close both fail", result)
	}
	if closeCalls != 1 {
		t.Fatalf("Close calls=%d, want exactly one", closeCalls)
	}
}


type closeErrorRowsIterator struct {
	row Value
	yielded bool
	closeErr error
	closeCalls int
}

func (it *closeErrorRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.yielded {
		return Value{}, false, nil
	}
	it.yielded = true
	return it.row, true, nil
}

func (it *closeErrorRowsIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *closeErrorRowsIterator) tableIteratorCleanupPending() bool { return false }

type cancelOnAddAccumulator struct {
	cancel context.CancelFunc
	added  bool
}

func (a *cancelOnAddAccumulator) Add(Value, *EvaluationContext) error {
	if !a.added {
		a.added = true
		a.cancel()
	}
	return nil
}

func (a *cancelOnAddAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(1), nil
}

func TestGroupIncrementalPreservesCancellationAndSourceCloseErrors(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	closeErr := errors.New("source iterator close failed")
	iterator := &closeErrorRowsIterator{row: row, closeErr: closeErr}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	evaluation := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evaluation, []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator {
			return &cancelOnAddAccumulator{cancel: cancel}
		},
	}}, GroupKindLocal)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("GroupIncremental error=%v, want context cancellation", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("GroupIncremental error=%v, want source iterator Close error too", err)
	}
	if result != nil {
		t.Fatalf("result=%#v, want nil after cancellation and cleanup failure", result)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("source iterator Close calls=%d, want exactly 1", iterator.closeCalls)
	}
}


func TestGroupIncrementalRejectsResultWhenSourceCloseFailsAfterExhaustion(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	closeErr := errors.New("source close failed after exhaustion")
	iterator := &closeErrorRowsIterator{row: row, closeErr: closeErr}
	source, err := NewLazyTable([]TableColumn{{Name: "key", TypeName: "text"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.GroupIncremental(NewEvaluationContext(), []string{"key"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator { return &testCountAccumulator{} },
	}}, GroupKindLocal)
	if !errors.Is(err, closeErr) {
		t.Fatalf("GroupIncremental error=%v, want source Close error", err)
	}
	if result != nil {
		t.Fatalf("result=%#v, want nil when source cleanup fails after successful aggregation", result)
	}
	if iterator.closeCalls != 1 {
		t.Fatalf("source iterator Close calls=%d, want exactly 1", iterator.closeCalls)
	}
}


func TestGroupIncrementalCancellationReleasesJoinDistinctPipeline(t *testing.T) {
	leftCloses, rightCloses := 0, 0
	left, right := joinGroupPipelineTables(t, &leftCloses, &rightCloses)
	joined, err := left.JoinLazy(right, []string{"dept_id"}, []string{"id"}, JoinKindInner)
	if err != nil { t.Fatal(err) }

	distinctInput, err := NewLazyTable(joined.Columns(), func() (TableRowIterator, error) {
		joinIterator, openErr := joined.Iterate()
		if openErr != nil { return nil, openErr }
		return &distinctTableIterator{inner: joinIterator, keyNames: []string{"dept_id"}}, nil
	})
	if err != nil { t.Fatal(err) }

	hostCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := NewEvaluationContextWithContext(hostCtx)
	result, err := distinctInput.GroupIncremental(ctx, []string{"dept_id"}, []IncrementalTableAggregation{{
		Name: "count",
		NewAccumulator: func() TableAccumulator {
			return &cancelOnAddAccumulator{cancel: cancel}
		},
	}}, GroupKindGlobal)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("GroupIncremental error=%v, want context.Canceled", err)
	}
	if result != nil {
		t.Fatalf("result=%v, want nil after cancellation", result)
	}
	if leftCloses != 1 || rightCloses != 1 {
		t.Fatalf("source close counts: left=%d right=%d, want exactly one each", leftCloses, rightCloses)
	}
	// The single joined output record was emitted into the downstream
	// pipeline, so its logical output charge remains. All retained operator
	// state and GroupIncremental's temporary working set must be gone.
	const emittedJoinRecordBytes int64 = 24 + 4*24
	if got := ctx.BytesConsumed(); got != emittedJoinRecordBytes {
		t.Fatalf("bytes after cancelled Join->Distinct->GroupIncremental=%d, want only emitted intermediate record charge %d", got, emittedJoinRecordBytes)
	}
}


type cancelOnEmptyEOFGroupsIterator struct {
	cancel     context.CancelFunc
	closeCalls int
}

func (it *cancelOnEmptyEOFGroupsIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.cancel()
	return Value{}, false, nil
}
func (it *cancelOnEmptyEOFGroupsIterator) Close() error { it.closeCalls++; return nil }

func (it *cancelOnEmptyEOFGroupsIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupIncrementalRejectsSourceEOFThatCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	iterator := &cancelOnEmptyEOFGroupsIterator{cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name:"key", TypeName:"text"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, nil, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after EOF cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if iterator.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", iterator.closeCalls) }
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after EOF cancellation=%d, want 0", got) }
}

type cancelingGroupAccumulator struct {
	cancel context.CancelFunc
	addCalls int
	resultCalls int
	closeCalls int
	cancelInResult bool
	cancelInClose bool
}
func (a *cancelingGroupAccumulator) Add(Value, *EvaluationContext) error {
	a.addCalls++
	if !a.cancelInResult && !a.cancelInClose { a.cancel() }
	return nil
}
func (a *cancelingGroupAccumulator) Result(*EvaluationContext) (Value, error) {
	a.resultCalls++
	if a.cancelInResult { a.cancel() }
	return NumberFromInt64(1), nil
}
func (a *cancelingGroupAccumulator) Close() error {
	a.closeCalls++
	if a.cancelInClose { a.cancel() }
	return nil
}

func TestGroupIncrementalClosesAccumulatorWhenAddCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	accumulator := &cancelingGroupAccumulator{cancel:cancel}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return accumulator },
	}}, GroupKindLocal)
	if result != nil { t.Fatalf("result=%#v, want nil after Add cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if accumulator.addCalls != 1 || accumulator.resultCalls != 0 || accumulator.closeCalls != 1 {
		t.Fatalf("accumulator lifecycle: Add=%d Result=%d Close=%d, want 1, 0, 1", accumulator.addCalls, accumulator.resultCalls, accumulator.closeCalls)
	}
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after Add cancellation=%d, want 0", got) }
}

func TestGroupIncrementalRejectsResultThatCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	accumulator := &cancelingGroupAccumulator{cancel:cancel, cancelInResult:true}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return accumulator },
	}}, GroupKindLocal)
	if result != nil { t.Fatalf("result=%#v, want nil after Result cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if accumulator.addCalls != 1 || accumulator.resultCalls != 1 || accumulator.closeCalls != 1 {
		t.Fatalf("accumulator lifecycle: Add=%d Result=%d Close=%d, want 1, 1, 1", accumulator.addCalls, accumulator.resultCalls, accumulator.closeCalls)
	}
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after Result cancellation=%d, want 0", got) }
}


func TestGroupIncrementalClosesAccumulatorWhenFactoryCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	accumulator := &cancelingGroupAccumulator{cancel:cancel}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator {
			cancel()
			return accumulator
		},
	}}, GroupKindLocal)
	if result != nil { t.Fatalf("result=%#v, want nil after factory cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if accumulator.addCalls != 0 || accumulator.resultCalls != 0 || accumulator.closeCalls != 1 {
		t.Fatalf("accumulator lifecycle: Add=%d Result=%d Close=%d, want 0, 0, 1", accumulator.addCalls, accumulator.resultCalls, accumulator.closeCalls)
	}
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after factory cancellation=%d, want 0", got) }
}


type cancelOnGroupCloseIterator struct {
	cancel context.CancelFunc
	closeCalls int
}
func (it *cancelOnGroupCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}
func (it *cancelOnGroupCloseIterator) Close() error {
	it.closeCalls++
	it.cancel()
	return nil
}

func (it *cancelOnGroupCloseIterator) tableIteratorCleanupPending() bool { return false }

func TestGroupIncrementalRejectsSourceCloseThatCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	iterator := &cancelOnGroupCloseIterator{cancel: cancel}
	source, err := NewLazyTable([]TableColumn{{Name:"key", TypeName:"text"}}, func() (TableRowIterator, error) {
		return iterator, nil
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, nil, GroupKindGlobal)
	if result != nil { t.Fatalf("result=%#v, want nil after source Close cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if iterator.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", iterator.closeCalls) }
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after source Close cancellation=%d, want 0", got) }
}

func TestGroupIncrementalRejectsAccumulatorCloseThatCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	accumulator := &cancelingGroupAccumulator{cancel: cancel, cancelInClose: true}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return accumulator },
	}}, GroupKindLocal)
	if result != nil { t.Fatalf("result=%#v, want nil after accumulator Close cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if accumulator.addCalls != 1 || accumulator.resultCalls != 1 || accumulator.closeCalls != 1 {
		t.Fatalf("accumulator lifecycle: Add=%d Result=%d Close=%d, want 1, 1, 1", accumulator.addCalls, accumulator.resultCalls, accumulator.closeCalls)
	}
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after accumulator Close cancellation=%d, want 0", got) }
}

type cancelOnRetainedBytesAccumulator struct {
	cancel context.CancelFunc
	closeCalls int
}
func (a *cancelOnRetainedBytesAccumulator) Add(Value, *EvaluationContext) error { return nil }
func (a *cancelOnRetainedBytesAccumulator) Result(*EvaluationContext) (Value, error) {
	return NumberFromInt64(1), nil
}
func (a *cancelOnRetainedBytesAccumulator) RetainedBytes() int64 {
	a.cancel()
	return 0
}
func (a *cancelOnRetainedBytesAccumulator) Close() error {
	a.closeCalls++
	return nil
}

func TestGroupIncrementalRejectsRetainedBytesCallbackThatCancelsContext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	accumulator := &cancelOnRetainedBytesAccumulator{cancel: cancel}
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
	})
	if err != nil { t.Fatal(err) }
	evalContext := NewEvaluationContextWithContext(host)
	result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
		Name:"value", NewAccumulator:func() TableAccumulator { return accumulator },
	}}, GroupKindLocal)
	if result != nil { t.Fatalf("result=%#v, want nil after RetainedBytes cancellation", result) }
	if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
	if accumulator.closeCalls != 1 { t.Fatalf("accumulator Close calls=%d, want 1", accumulator.closeCalls) }
	if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes after RetainedBytes cancellation=%d, want 0", got) }
}


type cancelOnNthRetainedBytesAccumulator struct {
	cancel context.CancelFunc
	cancelAt int
	retainedCalls int
	addCalls int
	resultCalls int
	closeCalls int
}

func (a *cancelOnNthRetainedBytesAccumulator) Add(Value, *EvaluationContext) error {
	a.addCalls++
	return nil
}
func (a *cancelOnNthRetainedBytesAccumulator) Result(*EvaluationContext) (Value, error) {
	a.resultCalls++
	return NumberFromInt64(1), nil
}
func (a *cancelOnNthRetainedBytesAccumulator) RetainedBytes() int64 {
	a.retainedCalls++
	if a.retainedCalls == a.cancelAt { a.cancel() }
	return 0
}
func (a *cancelOnNthRetainedBytesAccumulator) Close() error {
	a.closeCalls++
	return nil
}

func TestGroupIncrementalRetainedBytesCancellationAfterAddAndResult(t *testing.T) {
	for _, tc := range []struct {
		name string
		cancelAt int
		wantAdds int
		wantResults int
	}{
		{name:"after Add", cancelAt:2, wantAdds:1, wantResults:0},
		{name:"after Result", cancelAt:3, wantAdds:1, wantResults:1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			accumulator := &cancelOnNthRetainedBytesAccumulator{cancel:cancel, cancelAt:tc.cancelAt}
			source, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name:"key", Value:TextValue("x")}),
			})
			if err != nil { t.Fatal(err) }
			evalContext := NewEvaluationContextWithContext(host)
			result, err := source.GroupIncremental(evalContext, []string{"key"}, []IncrementalTableAggregation{{
				Name:"value", NewAccumulator:func() TableAccumulator { return accumulator },
			}}, GroupKindLocal)
			if result != nil { t.Fatalf("result=%#v, want nil after RetainedBytes cancellation", result) }
			if !errors.Is(err, context.Canceled) { t.Fatalf("error=%v, want context.Canceled", err) }
			if accumulator.retainedCalls != tc.cancelAt {
				t.Fatalf("RetainedBytes calls=%d, want %d", accumulator.retainedCalls, tc.cancelAt)
			}
			if accumulator.addCalls != tc.wantAdds || accumulator.resultCalls != tc.wantResults {
				t.Fatalf("Add=%d Result=%d, want %d %d", accumulator.addCalls, accumulator.resultCalls, tc.wantAdds, tc.wantResults)
			}
			if accumulator.closeCalls != 1 { t.Fatalf("Close calls=%d, want 1", accumulator.closeCalls) }
			if got := evalContext.BytesConsumed(); got != 0 { t.Fatalf("temporary bytes=%d, want 0", got) }
		})
	}
}

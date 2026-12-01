package runtime

import (
	"errors"
	"testing"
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
	if stats.GroupRetainedBytes!=304 || stats.GroupHashIndexBytes<=64 {
		t.Fatalf("group memory counters=%#v",stats)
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
	_, err = source.GroupIncremental(NewEvaluationContext(), []string{"key"}, nil, GroupKindGlobal)
	if !errors.Is(err, closeFailure) { t.Fatalf("error=%v, want source close failure",err) }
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

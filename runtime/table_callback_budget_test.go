package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func valueSlotSize() uintptr { return unsafe.Sizeof(Value{}) }

func budgetProbeFunction(name string, calls *int, observedBytes *int64) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			(*calls)++
			if observedBytes != nil {
				*observedBytes = context.BytesConsumed() - 2*int64(valueSlotSize())
			}
			return NumberFromInt64(0), nil
		},
	})
}

func TestTableGroupComparerReservesArgumentsBeforeCallback(t *testing.T) {
	calls := 0
	comparer := budgetProbeFunction("groupComparer", &calls, nil)
	ctx := NewEvaluationContextWithLimits(nil, 10, 2*int64(valueSlotSize())-1)
	_, err := tableGroupKeysEqual([]Value{TextValue("a")}, []Value{TextValue("b")}, comparer, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("group comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("group comparer calls = %d, want 0", calls)
	}
}

func TestNestedJoinComparerReservesArgumentsBeforeCallback(t *testing.T) {
	calls := 0
	comparer := budgetProbeFunction("joinComparer", &calls, nil)
	left := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	right := mustRecord(t, RecordField{Name: "key", Value: TextValue("b")})
	ctx := NewEvaluationContextWithLimits(nil, 10, 2*int64(valueSlotSize())-1)
	_, err := tableRowsMatchWithComparers(left, right, []string{"key"}, []string{"key"}, []Value{comparer}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("join comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("join comparer calls = %d, want 0", calls)
	}
}

func budgetProbeUnaryFunction(name string, calls *int, observedBytes *int64) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "table"}},
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			(*calls)++
			if observedBytes != nil {
				*observedBytes = context.BytesConsumed() - int64(valueSlotSize())
			}
			return NumberFromInt64(1), nil
		},
	})
}

func TestTableSortComparerReservesArgumentsBeforeCallback(t *testing.T) {
	table := newSortTestTable(t)
	var observed int64
	calls := 0
	comparer := budgetProbeFunction("sortComparer", &calls, &observed)
	if _, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, comparer); err != nil {
		t.Fatal(err)
	}
	if calls == 0 || observed == 0 {
		t.Fatal("probe sort did not invoke comparer or observe its budget")
	}
	calls = 0
	ctx := NewEvaluationContextWithLimits(nil, 100, observed+2*int64(valueSlotSize())-1)
	_, err := table.SortBy(ctx, []SortCriterion{{Column: "key"}}, comparer)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("SortBy error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("sort comparer calls = %d, want 0", calls)
	}
}

func TestTableGroupAggregationReservesArgumentBeforeCallback(t *testing.T) {
	source, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	var observed int64
	calls := 0
	aggregation := budgetProbeUnaryFunction("groupAggregation", &calls, &observed)
	if _, err := source.Group(NewEvaluationContext(), []string{"key"}, []TableAggregation{{Name: "count", Function: aggregation}}, GroupKindLocal); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || observed == 0 {
		t.Fatalf("probe aggregation calls=%d observed bytes=%d", calls, observed)
	}
	calls = 0
	ctx := NewEvaluationContextWithLimits(nil, 100, observed+int64(valueSlotSize())-1)
	_, err = source.Group(ctx, []string{"key"}, []TableAggregation{{Name: "count", Function: aggregation}}, GroupKindLocal)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Group error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("group aggregation calls = %d, want 0", calls)
	}
}

func TestAggregateTableColumnReservesArgumentBeforeCallback(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(7)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "nested", Value: TableValue(nested)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	var observed int64
	calls := 0
	aggregation := budgetProbeUnaryFunction("nestedAggregation", &calls, &observed)
	aggregations := []TableAggregation{{Name: "count", Function: aggregation}}
	if _, err := source.AggregateTableColumn(NewEvaluationContext(), "nested", aggregations); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || observed == 0 {
		t.Fatalf("probe aggregation calls=%d observed bytes=%d", calls, observed)
	}
	calls = 0
	ctx := NewEvaluationContextWithLimits(nil, 100, observed+int64(valueSlotSize())-1)
	_, err = source.AggregateTableColumn(ctx, "nested", aggregations)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("AggregateTableColumn error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("nested aggregation calls = %d, want 0", calls)
	}
}

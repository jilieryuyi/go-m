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

func TestRecordTransformFieldsReservesArgumentBeforeCallback(t *testing.T) {
	record := mustRecord(t, RecordField{Name: "value", Value: NumberFromInt64(5)})
	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "recordTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	result, err := transformRecordFields([]Value{record, ListValue(TextValue("value"), transform)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 10, int64(valueSlotSize())-1)
	_, found, err := result.FieldWithContext("value", ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) || !found {
		t.Fatalf("Record.TransformFields field lookup = (found=%v, err=%v), want present field and byte-limit error", found, err)
	}
	if calls != 0 {
		t.Fatalf("Record.TransformFields callback calls = %d, want 0", calls)
	}
}

func TestMatchingRowsKeySelectorReservesArgumentBeforeCallback(t *testing.T) {
	left := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	right := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	calls := 0
	selector := FunctionValue(&NativeFunction{
		Name: "matchingKeySelector",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	ctx := NewEvaluationContextWithLimits(nil, 10, int64(valueSlotSize())-1)
	_, err := matchingRowEqualWithComparer(left, right, nil, selector, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("key selector error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("key selector calls = %d, want 0", calls)
	}
}

func TestMatchingRowsComparerReservesArgumentsBeforeCallback(t *testing.T) {
	left := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	right := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	calls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "matchingComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return LogicalValue(true), nil
		},
	})
	ctx := NewEvaluationContextWithLimits(nil, 10, 2*int64(valueSlotSize())-1)
	_, err := matchingRowEqualWithComparer(left, right, nil, comparer, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("comparer calls = %d, want 0", calls)
	}
}


func TestMatchingRowsReservesRuleStorageBeforeAllocation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	columnBytes := int64(unsafe.Sizeof(""))
	ctx := NewEvaluationContextWithLimits(nil, 10, columnBytes+ruleBytes-1)
	if _, err := prepareMatchingRowRules([]TableColumn{{Name: "id"}}, []Value{row}, TextValue("id"), false, ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("matching-row preparation error = %v, want byte-limit error", err)
	}
	if got := ctx.BytesConsumed(); got != columnBytes {
		t.Fatalf("bytes consumed after rejected rule reservation = %d, want %d", got, columnBytes)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, columnBytes+ruleBytes)
	rules, err := prepareMatchingRowRules([]TableColumn{{Name: "id"}}, []Value{row}, TextValue("id"), false, allowed)
	if err != nil {
		t.Fatalf("matching-row preparation at exact rule budget: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("prepared rules = %d, want 1", len(rules))
	}
	if got, want := allowed.BytesConsumed(), columnBytes+ruleBytes; got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}


func TestMatchingRowsBudgetsFallbackFieldSnapshotsBeforeForcing(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return NumberFromInt64(1), nil
		}),
	}})
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	fieldBytes := int64(unsafe.Sizeof(RecordField{}))
	nameBytes := int64(unsafe.Sizeof(""))
	ctx := NewEvaluationContextWithLimits(nil, 10, ruleBytes+fieldBytes+nameBytes-1)
	_, err := prepareMatchingRowRules([]TableColumn{{Name: "id"}}, []Value{row}, NullValue(), false, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("fallback criteria preparation error = %v, want byte-limit error", err)
	}
	if fieldCalls != 0 {
		t.Fatalf("fallback field evaluations = %d, want 0 before snapshot admission", fieldCalls)
	}
	if got, want := ctx.BytesConsumed(), ruleBytes+fieldBytes; got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}

func TestMatchingRowsBudgetsExplicitCriteriaColumnsOnce(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	columnBytes := int64(unsafe.Sizeof(""))
	wantBytes := 2*ruleBytes + columnBytes
	ctx := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	rules, err := prepareMatchingRowRules(
		[]TableColumn{{Name: "id"}},
		[]Value{first, second},
		TextValue("id"),
		false,
		ctx,
	)
	if err != nil {
		t.Fatalf("matching-row preparation at exact combined budget: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("prepared rules = %d, want 2", len(rules))
	}
	if got := ctx.BytesConsumed(); got != wantBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, wantBytes)
	}
	if len(rules[0].columns) != 1 || len(rules[1].columns) != 1 {
		t.Fatalf("explicit columns were not retained for both rules: %#v", rules)
	}
	if &rules[0].columns[0] != &rules[1].columns[0] {
		t.Fatal("explicit comparison columns were duplicated per rule")
	}
}


func TestMatchingRowsBudgetsExplicitListCriteriaMaterialization(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	criteriaValueBytes := int64(unsafe.Sizeof(Value{}))
	columnBytes := int64(unsafe.Sizeof(""))
	wantBytes := 2*ruleBytes + criteriaValueBytes + columnBytes
	ctx := NewEvaluationContextWithLimits(nil, 10, wantBytes)
	rules, err := prepareMatchingRowRules(
		[]TableColumn{{Name: "id"}},
		[]Value{first, second},
		ListValue(TextValue("id")),
		false,
		ctx,
	)
	if err != nil {
		t.Fatalf("list criteria preparation at exact combined budget: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("prepared rules = %d, want 2", len(rules))
	}
	if got := ctx.BytesConsumed(); got != wantBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, wantBytes)
	}
}


func TestMatchingRowsDynamicRuleCapacityReservedBeforeForcingFields(t *testing.T) {
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "id",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			return NumberFromInt64(1), nil
		}),
	}})
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index > 0 { return Value{}, false, nil }
		return row, true, nil
	}
	entries := Value{kind: KindList, listGenerator: generator}
	columnBytes := int64(unsafe.Sizeof(""))
	ctx := NewEvaluationContextWithLimits(nil, 2, columnBytes)
	_, err := prepareMatchingRowRulesFromList([]TableColumn{{Name: "id"}}, entries, TextValue("id"), false, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("dynamic rule preparation error = %v, want byte-limit error", err)
	}
	if fieldCalls != 0 {
		t.Fatalf("lazy field evaluations = %d, want 0 before rule-vector reservation", fieldCalls)
	}
	if got := ctx.BytesConsumed(); got != columnBytes {
		t.Fatalf("bytes consumed = %d, want criteria column reservation %d", got, columnBytes)
	}
}


func TestMatchingRowsReservesReplacementInputSlotBeforeNormalization(t *testing.T) {
	old := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	replacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	columnBytes := int64(unsafe.Sizeof(""))
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	replacementSlotBytes := int64(unsafe.Sizeof(Value{}))
	ctx := NewEvaluationContextWithLimits(nil, 10, columnBytes+ruleBytes+replacementSlotBytes-1)
	_, err := prepareMatchingRowRules(
		[]TableColumn{{Name: "id"}},
		[]Value{ListValue(old, replacement)},
		TextValue("id"),
		true,
		ctx,
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("replacement preparation error = %v, want byte-limit error", err)
	}
	if got, want := ctx.BytesConsumed(), columnBytes+ruleBytes; got != want {
		t.Fatalf("bytes consumed before rejected replacement input slot = %d, want %d", got, want)
	}
}


func TestMatchingRowsDynamicCapacityBudgetPrecedesListDemand(t *testing.T) {
	generatorCalls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(index + 1)}), true, nil
	}
	entries := Value{kind: KindList, listGenerator: generator}
	columnBytes := int64(unsafe.Sizeof(""))
	ctx := NewEvaluationContextWithLimits(nil, 10, columnBytes)
	_, err := prepareMatchingRowRulesFromList([]TableColumn{{Name: "id"}}, entries, TextValue("id"), false, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("dynamic rule preparation error = %v, want byte-limit error", err)
	}
	if generatorCalls != 0 {
		t.Fatalf("list generator calls = %d, want 0 before rule capacity reservation", generatorCalls)
	}
	if got := ctx.RowsConsumed(); got != 0 {
		t.Fatalf("rows consumed = %d, want 0 before list demand", got)
	}
	if got := ctx.BytesConsumed(); got != columnBytes {
		t.Fatalf("bytes consumed = %d, want criteria column reservation %d", got, columnBytes)
	}
}


func TestMatchingRowsDynamicGrowthBudgetStopsBeforeNextEntry(t *testing.T) {
	generatorCalls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatorCalls++
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(index + 1)}), true, nil
	}
	entries := Value{kind: KindList, listGenerator: generator}
	columnBytes := int64(unsafe.Sizeof(""))
	ruleBytes := int64(unsafe.Sizeof(matchingRowRule{}))
	ctx := NewEvaluationContextWithLimits(nil, 10, columnBytes+ruleBytes)
	_, err := prepareMatchingRowRulesFromList([]TableColumn{{Name: "id"}}, entries, TextValue("id"), false, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("dynamic rule preparation error = %v, want byte-limit error", err)
	}
	if generatorCalls != 1 {
		t.Fatalf("list generator calls = %d, want 1; second growth reservation must precede second demand", generatorCalls)
	}
	if got := ctx.RowsConsumed(); got != 1 {
		t.Fatalf("rows consumed = %d, want 1", got)
	}
	if got, want := ctx.BytesConsumed(), columnBytes+ruleBytes; got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}


func TestScopedTableIteratorCallbackRefundsArgumentOnEveryExit(t *testing.T) {
	tests := []struct {
		name string
		callback func(*EvaluationContext) (Value, error)
		wantErr bool
	}{
		{
			name: "success",
			callback: func(context *EvaluationContext) (Value, error) {
				if got, want := context.BytesConsumed(), int64(valueSlotSize()); got != want {
					t.Fatalf("callback bytes = %d, want %d", got, want)
				}
				return LogicalValue(true), nil
			},
		},
		{
			name: "error",
			callback: func(context *EvaluationContext) (Value, error) {
				if got, want := context.BytesConsumed(), int64(valueSlotSize()); got != want {
					t.Fatalf("callback bytes = %d, want %d", got, want)
				}
				return Value{}, errors.New("callback failed")
			},
			wantErr: true,
		},
		{
			name: "panic",
			callback: func(context *EvaluationContext) (Value, error) {
				if got, want := context.BytesConsumed(), int64(valueSlotSize()); got != want {
					t.Fatalf("callback bytes = %d, want %d", got, want)
				}
				panic("callback panic")
			},
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			context := NewEvaluationContextWithLimits(nil, 10, int64(valueSlotSize()))
			function := FunctionValue(&NativeFunction{
				Name: "scopedTablePredicate",
				Parameters: []NativeParameter{{Name: "row"}},
				Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
					return test.callback(context)
				},
			})
			_, entered, err := invokeTableIteratorCallbackWithEntryScoped(
				function,
				NumberFromInt64(1),
				context,
				"scoped table predicate",
			)
			if !entered {
				t.Fatal("callback was not entered")
			}
			if (err != nil) != test.wantErr {
				t.Fatalf("callback error = %v, wantErr=%t", err, test.wantErr)
			}
			if got := context.BytesConsumed(); got != 0 {
				t.Fatalf("bytes consumed after scoped callback = %d, want 0", got)
			}
		})
	}
}

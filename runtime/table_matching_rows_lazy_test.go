package runtime

import (
	"context"
	"errors"
	"testing"
)

type matchingRowsTestIterator struct {
	rows []Value
	index int
	closeCalls int
	closeErr error
	nextCalls int
	nextErr error
	nextErrOnce bool
}

func (it *matchingRowsTestIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.nextErr != nil {
		err := it.nextErr
		if it.nextErrOnce { it.nextErr = nil }
		return Value{}, false, err
	}
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *matchingRowsTestIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *matchingRowsTestIterator) tableIteratorCleanupPending() bool { return false }

func TestRemoveMatchingRowsLazyDefersSourceAndStreams(t *testing.T) {
	first := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	second := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	inner := &matchingRowsTestIterator{rows: []Value{first, second}}
	factoryCalls := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		factoryCalls++
		return inner, nil
	})
	if err != nil { t.Fatal(err) }

	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), []Value{first}, NullValue())
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 { t.Fatalf("source factory called before consumption: %d", factoryCalls) }

	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first result row: ok=%t err=%v", ok, err) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("result id lookup: found=%t err=%v", found, err) }
	if number, valid := value.Number(); !valid || number.RatString() != "2" {
		t.Fatalf("result id = %v; want 2", value)
	}
	if inner.index != 2 { t.Fatalf("source rows consumed = %d; want 2", inner.index) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d; want 1", inner.closeCalls) }
}

func TestReplaceMatchingRowsLazyUsesFirstMatchingRule(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	firstReplacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(10)})
	secondReplacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(20)})
	inner := &matchingRowsTestIterator{rows: []Value{sourceRow}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }

	rules := []Value{
		ListValue(sourceRow, firstReplacement),
		ListValue(sourceRow, secondReplacement),
	}
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), rules, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("replacement row: ok=%t err=%v", ok, err) }
	value, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("replacement id lookup: found=%t err=%v", found, err) }
	if number, valid := value.Number(); !valid || number.RatString() != "10" {
		t.Fatalf("replacement id = %v; want first rule's value 10", value)
	}
	if inner.index != 1 { t.Fatalf("source rows consumed = %d; want 1", inner.index) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if inner.closeCalls != 1 { t.Fatalf("source close calls = %d; want 1", inner.closeCalls) }
}

func TestRemoveMatchingRowsLazyWithNoRulesPassesRowsThrough(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("pass-through row: ok=%t err=%v", ok, err) }
	equal, err := matchingRowEqual(got, row, []string{"id"}, NewEvaluationContext())
	if err != nil || !equal { t.Fatalf("pass-through row mismatch: equal=%t err=%v", equal, err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
}


func TestMatchingRowsCloseIsIdempotentAndMakesNextTerminal(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	source := &matchingRowsTestIterator{rows: []Value{row}}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	matching, ok := unwrapValidatingTableIterator(iterator).(*matchingRowsIterator)
	if !ok { t.Fatalf("iterator type=%T, want *matchingRowsIterator", iterator) }

	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", source.closeCalls) }
	if !matching.closed || matching.inner != nil || matching.rules != nil {
		t.Fatal("matching iterator retained source or rule references after Close")
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next after Close=(ok=%v, err=%v), want clean terminal EOF", ok, err)
	}
}

func TestMatchingRowsCloseErrorIsReplayedWithoutReclosingSource(t *testing.T) {
	closeFailure := errors.New("matching rows source close failed")
	source := &matchingRowsTestIterator{closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	for i := 0; i < 2; i++ {
		if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
			t.Fatalf("Close #%d error=%v, want original close failure", i+1, closeErr)
		}
	}
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want exactly 1", source.closeCalls) }
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, closeFailure) {
		t.Fatalf("Next after failed Close=(ok=%v, err=%v), want cached close failure", ok, nextErr)
	}
}


func TestMatchingRowsPermanentSourceErrorClosesAndCachesCombinedError(t *testing.T) {
	sourceFailure := errors.New("matching rows source read failed")
	closeFailure := errors.New("matching rows source cleanup failed")
	source := &matchingRowsTestIterator{nextErr: sourceFailure, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return source, nil })
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, sourceFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next=(ok=%v, err=%v), want source and cleanup errors", ok, firstErr)
	}
	_, ok, replayErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(replayErr, sourceFailure) || !errors.Is(replayErr, closeFailure) {
		t.Fatalf("terminal replay=(ok=%v, err=%v), want both original causes", ok, replayErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close after terminal error=%v, want cached cleanup failure", closeErr)
	}
}

func TestMatchingRowsTransientSourceErrorCanBeRetried(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(41)})
	source := &matchingRowsTestIterator{rows: []Value{row}, nextErr: context.Canceled, nextErrOnce: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return source, nil })
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	if _, ok, firstErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(firstErr, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want transient cancellation", ok, firstErr)
	}
	got, ok, retryErr := iterator.Next(NewEvaluationContext())
	if retryErr != nil || !ok { t.Fatalf("retry Next=(ok=%v, err=%v), want row", ok, retryErr) }
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "41" { t.Fatalf("retry row id=%v found=%v err=%v", id, found, err) }
	if source.nextCalls != 2 || source.closeCalls != 0 {
		t.Fatalf("source calls Next=%d Close=%d, want 2 and 0 before EOF", source.nextCalls, source.closeCalls)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if source.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", source.closeCalls) }
}

func TestMatchingRowsEagerMaterializationPreservesSourceAndCloseErrors(t *testing.T) {
	sourceFailure := errors.New("matching rows eager source failed")
	closeFailure := errors.New("matching rows eager cleanup failed")
	for _, operation := range []string{"remove", "replace"} {
		t.Run(operation, func(t *testing.T) {
			source := &matchingRowsTestIterator{nextErr: sourceFailure, closeErr: closeFailure}
			table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) { return source, nil })
			if err != nil { t.Fatal(err) }
			var result *Table
			if operation == "remove" {
				result, err = table.RemoveMatchingRows(NewEvaluationContext(), nil, NullValue())
			} else {
				result, err = table.ReplaceMatchingRows(NewEvaluationContext(), nil, NullValue())
			}
			if result != nil || !errors.Is(err, sourceFailure) || !errors.Is(err, closeFailure) {
				t.Fatalf("eager result=%v err=%v, want both source and cleanup failures", result, err)
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want 1 and 1", source.nextCalls, source.closeCalls)
			}
		})
	}
}

func TestMatchingRowsComparerPreparationDoesNotForceUnusedLookupFields(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil { t.Fatal(err) }
	lookupFieldCalls := 0
	lookupRow := lazyRecordValue([]LazyRecordField{{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		lookupFieldCalls++
		return Value{}, errors.New("lookup field should not be forced during comparer preparation")
	})}})
	comparer := FunctionValue(&NativeFunction{
		Name: "AlwaysMatchWithoutReadingRows",
		Parameters: []NativeParameter{{Name: "source"}, {Name: "lookup"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) { return LogicalValue(true), nil },
	})
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContext(), []Value{lookupRow}, comparer)
	if err != nil { t.Fatal(err) }
	if lookupFieldCalls != 0 { t.Fatalf("lookup field forced during preparation %d times", lookupFieldCalls) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next=(ok=%v, err=%v), want EOF after comparer match", ok, err)
	}
	if lookupFieldCalls != 0 { t.Fatalf("lookup field forced despite comparer not reading it: %d", lookupFieldCalls) }
}

func TestMatchingRowsPreparationDoesNotPublishRulesAfterCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	lookupRow := lazyRecordValue([]LazyRecordField{{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		cancel()
		return NumberFromInt64(1), nil
	})}})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	result, err := table.RemoveMatchingRowsLazy(NewEvaluationContextWithContext(host), []Value{lookupRow}, NullValue())
	if result != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("preparation result=%v err=%v, want nil result and cancellation", result, err)
	}
}


func TestMatchingRowsExplicitCriteriaDoesNotForceUnusedLookupFields(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "remove"
		if replace { name = "replace" }
		t.Run(name, func(t *testing.T) {
			sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
			table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
			if err != nil { t.Fatal(err) }

			selectedCalls, unusedCalls := 0, 0
			lookupRow := lazyRecordValue([]LazyRecordField{
				{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					selectedCalls++
					return NumberFromInt64(1), nil
				})},
				{Name: "unused", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
					unusedCalls++
					return Value{}, errors.New("unselected lookup field must remain lazy")
				})},
			})

			var result *Table
			if replace {
				replacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
				result, err = table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(lookupRow, replacement)}, TextValue("id"))
			} else {
				result, err = table.RemoveMatchingRowsLazy(NewEvaluationContext(), []Value{lookupRow}, TextValue("id"))
			}
			if err != nil { t.Fatal(err) }
			if selectedCalls != 1 || unusedCalls != 0 {
				t.Fatalf("preparation field calls selected=%d unused=%d, want 1/0", selectedCalls, unusedCalls)
			}

			iterator, err := result.Iterate()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()
			row, ok, err := iterator.Next(NewEvaluationContext())
			if replace {
				if err != nil || !ok { t.Fatalf("replacement Next=(ok=%v, err=%v), want one row", ok, err) }
				id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
				if fieldErr != nil || !found || id.String() != "9" {
					t.Fatalf("replacement id=%v found=%v err=%v, want 9", id, found, fieldErr)
				}
			} else if err != nil || ok {
				t.Fatalf("removal Next=(ok=%v, err=%v), want EOF", ok, err)
			}
			if selectedCalls != 1 || unusedCalls != 0 {
				t.Fatalf("execution field calls selected=%d unused=%d, want 1/0", selectedCalls, unusedCalls)
			}
		})
	}
}


func matchingRowsGeneratedReplacementPair(t *testing.T, limit int64, selectorCalls, nextCalls *int) Value {
	t.Helper()
	initial := FunctionValue(stdlibFunction("matching.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(0), nil
	}))
	condition := FunctionValue(stdlibFunction("matching.condition", []string{"state"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
		number, ok := args[0].Number()
		if !ok { return Value{}, ErrTypeMismatch }
		return LogicalValue(number.Num().Int64() < limit), nil
	}))
	next := FunctionValue(stdlibFunction("matching.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		(*nextCalls)++
		return NumberFromInt64(int64(*nextCalls)), nil
	}))
	old := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	replacement := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	extra := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)})
	selector := FunctionValue(stdlibFunction("matching.selector", []string{"state"}, nil, func(args []Value, _ *EvaluationContext) (Value, error) {
		(*selectorCalls)++
		switch args[0].String() {
		case "0": return old, nil
		case "1": return replacement, nil
		default: return extra, nil
		}
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next, selector}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	return generated
}

func TestMatchingReplacementPairReadsOnlyTwoGeneratedItems(t *testing.T) {
	selectorCalls, nextCalls := 0, 0
	pair := matchingRowsGeneratedReplacementPair(t, 2, &selectorCalls, &nextCalls)
	old, replacement, err := matchingReplacementPair(pair, NewEvaluationContext(), 0)
	if err != nil { t.Fatalf("matching replacement pair: %v", err) }
	if old.Kind() != KindRecord || replacement.Kind() != KindRecord {
		t.Fatalf("pair kinds = %v/%v, want records", old.Kind(), replacement.Kind())
	}
	if selectorCalls != 2 {
		t.Fatalf("selector calls = %d, want 2", selectorCalls)
	}
	if nextCalls != 2 {
		t.Fatalf("next calls = %d, want 2 (the third-item EOF check)", nextCalls)
	}
}

func TestMatchingReplacementPairStopsAfterDetectingThirdGeneratedItem(t *testing.T) {
	selectorCalls, nextCalls := 0, 0
	pair := matchingRowsGeneratedReplacementPair(t, 100, &selectorCalls, &nextCalls)
	_, _, err := matchingReplacementPair(pair, NewEvaluationContext(), 0)
	if err == nil {
		t.Fatal("expected a generated replacement with more than two items to be rejected")
	}
	if selectorCalls != 3 {
		t.Fatalf("selector calls = %d, want 3; pair validation must not materialize the remaining list", selectorCalls)
	}
	if nextCalls != 2 {
		t.Fatalf("next calls = %d, want 2; only the third item should be inspected", nextCalls)
	}
}


func TestMatchingRowsPreparesGeneratedOuterRulesIncrementally(t *testing.T) {
	generatedCalls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatedCalls++
		if index >= 2 { return Value{}, false, nil }
		row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(index + 1)})
		return row, true, nil
	}
	entries := Value{kind: KindList, listGenerator: generator}
	ctx := NewEvaluationContextWithLimits(nil, 2, 4096)
	rules, err := prepareMatchingRowRulesFromList([]TableColumn{{Name: "id"}}, entries, TextValue("id"), false, ctx)
	if err != nil { t.Fatalf("prepare generated rules: %v", err) }
	if len(rules) != 2 { t.Fatalf("prepared rules = %d, want 2", len(rules)) }
	if generatedCalls != 3 { t.Fatalf("generator calls = %d, want 3 including EOF probe", generatedCalls) }
	if got := ctx.RowsConsumed(); got != 2 { t.Fatalf("rows consumed = %d, want 2", got) }
}

func TestMatchingRowsGeneratedOuterRulesStopAtRowBudget(t *testing.T) {
	generatedCalls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		generatedCalls++
		return mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(index + 1)}), true, nil
	}
	entries := Value{kind: KindList, listGenerator: generator}
	ctx := NewEvaluationContextWithLimits(nil, 2, 4096)
	_, err := prepareMatchingRowRulesFromList([]TableColumn{{Name: "id"}}, entries, TextValue("id"), false, ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) { t.Fatalf("prepare error = %v, want row limit", err) }
	if generatedCalls != 3 {
		t.Fatalf("generator calls = %d, want 3 (the rejected third item may be memoized, but later entries must remain untouched)", generatedCalls)
	}
	if got := ctx.RowsConsumed(); got != 2 { t.Fatalf("rows consumed = %d, want 2", got) }
}

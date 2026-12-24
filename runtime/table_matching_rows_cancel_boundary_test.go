package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestMatchingRowsRetainsComparerDecisionWhenCallbackCancels(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelAfterMatch",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			cancel()
			return LogicalValue(true), nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after successful comparer", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement row", ok, err)
	}
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "9" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 9", id, found, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after retry=%d, want exactly 1", comparerCalls)
	}
}

func TestMatchingRowsResumesUnaryKeySelectorBetweenArguments(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	selectorCalls := 0
	selector := FunctionValue(&NativeFunction{
		Name:       "CancelFirstKey",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			if selectorCalls == 1 {
				cancel()
			}
			value, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("id field missing")
			}
			return value, nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, selector)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after source key", ok, err)
	}
	if selectorCalls != 1 {
		t.Fatalf("selector calls after cancellation=%d, want 1", selectorCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, err)
	}
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "8" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 8", id, found, err)
	}
	if selectorCalls != 2 {
		t.Fatalf("selector calls after retry=%d, want 2 (one per key)", selectorCalls)
	}
}

func TestMatchingRowsResumesMultiColumnComparisonAfterFieldCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	leftCalls := map[string]int{}
	sourceRow := lazyRecordValue([]LazyRecordField{
		{Name: "a", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftCalls["a"]++
			return NumberFromInt64(1), nil
		})},
		{Name: "b", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftCalls["b"]++
			cancel()
			return NumberFromInt64(2), nil
		})},
	})
	oldRow := mustRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(1)},
		RecordField{Name: "b", Value: NumberFromInt64(2)},
	)
	newRow := mustRecord(t,
		RecordField{Name: "a", Value: NumberFromInt64(10)},
		RecordField{Name: "b", Value: NumberFromInt64(20)},
	)
	source, err := NewLazyTable([]TableColumn{{Name: "a"}, {Name: "b"}}, func() (TableRowIterator, error) {
		return &countingTransformRowsIterator{rows: []Value{sourceRow}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation during second comparison field", ok, err)
	}
	if leftCalls["a"] != 1 || leftCalls["b"] != 1 {
		t.Fatalf("field evaluations after cancellation=%v, want a=1 b=1", leftCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, err)
	}
	for name, want := range map[string]string{"a": "10", "b": "20"} {
		value, found, err := got.FieldWithContext(name, NewEvaluationContext())
		if err != nil || !found || value.String() != want {
			t.Fatalf("replacement field %q=%v found=%v err=%v, want %s", name, value, found, err, want)
		}
	}
	if leftCalls["a"] != 1 || leftCalls["b"] != 1 {
		t.Fatalf("field evaluations after retry=%v, want a=1 b=1", leftCalls)
	}
}

func TestMatchingRowsResumesNestedCompositeEqualityAfterCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	firstCalls, secondCalls := 0, 0
	first := lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		firstCalls++
		return NumberFromInt64(1), nil
	})})
	second := lazyListValue([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
		secondCalls++
		if secondCalls == 1 {
			cancel()
		}
		return NumberFromInt64(2), nil
	})})
	sourceKey := ListValue(first, second)
	lookupKey := ListValue(ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(2)))
	sourceRow := mustRecord(t, RecordField{Name: "key", Value: sourceKey})
	oldRow := mustRecord(t, RecordField{Name: "key", Value: lookupKey})
	newRow := mustRecord(t, RecordField{Name: "key", Value: TextValue("replaced")})
	source, err := NewLazyTable([]TableColumn{{Name: "key"}}, func() (TableRowIterator, error) {
		return &countingTransformRowsIterator{rows: []Value{sourceRow}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want nested equality cancellation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("nested thunk calls after cancellation: first=%d second=%d, want 1/1", firstCalls, secondCalls)
	}
	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, err)
	}
	value, found, err := got.FieldWithContext("key", NewEvaluationContext())
	text, isText := value.Text()
	if err != nil || !found || !isText || text != "replaced" {
		t.Fatalf("replacement key=%v found=%v err=%v", value, found, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("nested thunk calls after retry: first=%d second=%d, want 1/2", firstCalls, secondCalls)
	}
}

func TestMatchingRowsCommitsFalseComparerDecisionBeforeCancellation(t *testing.T) {
	firstOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)})
	firstNew := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	secondOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	secondNew := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelAfterNonMatch",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			if comparerCalls == 1 {
				cancel()
				return LogicalValue(false), nil
			}
			return LogicalValue(true), nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(
		NewEvaluationContext(),
		[]Value{
			ListValue(firstOld, firstNew),
			ListValue(secondOld, secondNew),
		},
		comparer,
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after non-match decision", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want second replacement row", ok, err)
	}
	id, found, err := got.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "8" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 8", id, found, err)
	}
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (one per rule)", comparerCalls)
	}
}

func TestRemoveMatchingRowsCommitsFalseComparerDecisionBeforeCancellation(t *testing.T) {
	firstOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(99)})
	secondOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CancelAfterRemoveNonMatch",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			if comparerCalls == 1 {
				cancel()
				return LogicalValue(false), nil
			}
			return LogicalValue(true), nil
		},
	})
	result, err := table.RemoveMatchingRowsLazy(
		NewEvaluationContext(),
		[]Value{firstOld, secondOld},
		comparer,
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after non-match decision", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after cancellation=%d, want 1", comparerCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want EOF after matching row is removed", ok, err)
	}
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 (one per rule)", comparerCalls)
	}
}

func TestMatchingRowsPreservesSourceWhenAllRulesMissAcrossCancellation(t *testing.T) {
	for _, operation := range []string{"remove", "replace"} {
		t.Run(operation, func(t *testing.T) {
			sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
			firstOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(90)})
			secondOld := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(91)})
			table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
			if err != nil {
				t.Fatal(err)
			}

			host, cancel := context.WithCancel(context.Background())
			comparerCalls := 0
			comparer := FunctionValue(&NativeFunction{
				Name:       "CancelAfterAllMisses",
				Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
				Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
					comparerCalls++
					if comparerCalls == 2 {
						cancel()
					}
					return LogicalValue(false), nil
				},
			})

			var result *Table
			if operation == "remove" {
				result, err = table.RemoveMatchingRowsLazy(NewEvaluationContext(), []Value{firstOld, secondOld}, comparer)
			} else {
				firstNew := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
				secondNew := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)})
				result, err = table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{
					ListValue(firstOld, firstNew),
					ListValue(secondOld, secondNew),
				}, comparer)
			}
			if err != nil {
				t.Fatal(err)
			}
			iterator, err := result.Iterate()
			if err != nil {
				t.Fatal(err)
			}
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next=(ok=%v, err=%v), want cancellation after second non-match", ok, err)
			}
			if comparerCalls != 2 {
				t.Fatalf("comparer calls after cancellation=%d, want 2", comparerCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next=(ok=%v, err=%v), want unchanged source row", ok, err)
			}
			id, found, err := got.FieldWithContext("id", NewEvaluationContext())
			if err != nil || !found || id.String() != "1" {
				t.Fatalf("source id=%v found=%v err=%v, want 1", id, found, err)
			}
			if comparerCalls != 2 {
				t.Fatalf("comparer calls after retry=%d, want exactly 2", comparerCalls)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("terminal Next=(ok=%v, err=%v), want EOF", ok, err)
			}
		})
	}
}

func TestMatchingRowsIteratorsKeepIndependentProgress(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "CountIndependentComparisons",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			return LogicalValue(true), nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(
		NewEvaluationContext(),
		[]Value{ListValue(oldRow, newRow)},
		comparer,
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	for index, iterator := range []TableRowIterator{first, second} {
		got, ok, nextErr := iterator.Next(NewEvaluationContext())
		if nextErr != nil || !ok {
			t.Fatalf("iterator %d Next=(ok=%v, err=%v), want replacement", index, ok, nextErr)
		}
		id, found, fieldErr := got.FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !found || id.String() != "2" {
			t.Fatalf("iterator %d replacement id=%v found=%v err=%v, want 2", index, id, found, fieldErr)
		}
		if comparerCalls != index+1 {
			t.Fatalf("comparer calls after iterator %d=%d, want %d", index, comparerCalls, index+1)
		}
	}

	for index, iterator := range []TableRowIterator{second, first} {
		if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
			t.Fatalf("iterator %d terminal Next=(ok=%v, err=%v), want EOF", index, ok, nextErr)
		}
	}
	if comparerCalls != 2 {
		t.Fatalf("total comparer calls=%d, want one independent call per iterator", comparerCalls)
	}
}

type closeTrackingMatchingRowsIterator struct {
	rows   []Value
	index  int
	closed bool
}

func (it *closeTrackingMatchingRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *closeTrackingMatchingRowsIterator) Close() error {
	it.closed = true
	return nil
}

func (it *closeTrackingMatchingRowsIterator) tableIteratorCleanupPending() bool { return false }

func TestMatchingRowsCloseReleasesPendingStateAndClosesSource(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)})
	inner := &closeTrackingMatchingRowsIterator{rows: []Value{sourceRow}}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.ReplaceMatchingRowsLazy(
		NewEvaluationContext(),
		[]Value{ListValue(oldRow, newRow)},
		NullValue(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	matching, ok := unwrapValidatingTableIterator(iterator).(*matchingRowsIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want *matchingRowsIterator", iterator)
	}

	matching.pending = sourceRow
	matching.hasPending = true
	matching.pendingMatched = true
	matching.pendingEquality = newValueEqualityState(ListValue(NumberFromInt64(1)), ListValue(NumberFromInt64(1)))
	matching.pendingRuleDone = true
	matching.pendingRuleMatched = true
	matching.pendingColumnIndex = 3
	matching.pendingLeftField = TextValue("left")
	matching.hasPendingLeftField = true
	matching.pendingRightField = TextValue("right")
	matching.hasPendingRightField = true
	matching.pendingLeftKey = TextValue("left-key")
	matching.hasPendingLeftKey = true
	matching.pendingRightKey = TextValue("right-key")
	matching.hasPendingRightKey = true

	if err := matching.Close(); err != nil {
		t.Fatalf("Close() error=%v", err)
	}
	if !inner.closed {
		t.Fatal("Close() did not close the source iterator")
	}
	if matching.hasPending || matching.pendingMatched || matching.pending.IsValid() {
		t.Fatal("Close() retained the pending source row")
	}
	if matching.pendingEquality != nil || matching.pendingRuleDone || matching.pendingRuleMatched || matching.pendingColumnIndex != 0 {
		t.Fatal("Close() retained pending equality/rule progress")
	}
	if matching.hasPendingLeftField || matching.hasPendingRightField || matching.pendingLeftField.IsValid() || matching.pendingRightField.IsValid() {
		t.Fatal("Close() retained pending comparison fields")
	}
	if matching.hasPendingLeftKey || matching.hasPendingRightKey || matching.pendingLeftKey.IsValid() || matching.pendingRightKey.IsValid() {
		t.Fatal("Close() retained pending key values")
	}
}

func TestMatchingRowsResumesNestedEqualityAfterRowBudgetExhaustion(t *testing.T) {
	sourceNested := equalityRecord(t,
		RecordField{Name: "inner", Value: NumberFromInt64(7)},
	)
	lookupNested := equalityRecord(t,
		RecordField{Name: "inner", Value: NumberFromInt64(7)},
	)
	sourceRow := mustRecord(t, RecordField{Name: "key", Value: sourceNested})
	lookupRow := mustRecord(t, RecordField{Name: "key", Value: lookupNested})
	replacement := mustRecord(t, RecordField{Name: "key", Value: TextValue("replaced")})
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}
	result, err := table.ReplaceMatchingRowsLazy(
		NewEvaluationContext(),
		[]Value{ListValue(lookupRow, replacement)},
		NullValue(),
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithRowLimit(context.Background(), 1)
	if _, ok, nextErr := iterator.Next(limited); ok || !errors.Is(nextErr, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next=(ok=%v, err=%v), want row-budget exhaustion", ok, nextErr)
	}
	matching, ok := unwrapValidatingTableIterator(iterator).(*matchingRowsIterator)
	if !ok {
		t.Fatalf("iterator type=%T, want *matchingRowsIterator", iterator)
	}
	if matching.pendingEquality == nil || !matching.hasPending {
		t.Fatal("nested equality checkpoint or pending source row was lost after budget exhaustion")
	}
	if matching.ruleIndex != 0 {
		t.Fatalf("rule cursor=%d, want uncommitted rule 0", matching.ruleIndex)
	}

	got, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement row", ok, nextErr)
	}
	key, found, fieldErr := got.FieldWithContext("key", NewEvaluationContext())
	if fieldErr != nil || !found {
		t.Fatalf("replacement key found=%v err=%v", found, fieldErr)
	}
	if value, _ := key.Text(); value != "replaced" {
		t.Fatalf("replacement key=%q, want replaced", value)
	}
	if matching.pendingEquality != nil || matching.hasPending {
		t.Fatal("successful retry retained completed matching state")
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || ok {
		t.Fatalf("terminal Next=(ok=%v, err=%v), want EOF", ok, nextErr)
	}
}

func TestMatchingRowsDoesNotCommitComparerDecisionOnOrdinaryError(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	callbackErr := errors.New("temporary comparer failure")
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name:       "FailOnceComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			if comparerCalls == 1 {
				return Value{}, callbackErr
			}
			return LogicalValue(true), nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, comparer)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, callbackErr) {
		t.Fatalf("first Next=(ok=%v, err=%v), want original comparer error", ok, nextErr)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls after error=%d, want 1", comparerCalls)
	}

	got, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, nextErr)
	}
	id, found, fieldErr := got.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "9" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 9", id, found, fieldErr)
	}
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2", comparerCalls)
	}
}

func TestMatchingRowsRetainsSuccessfulKeySelectorWhenLookupSelectorErrors(t *testing.T) {
	oldRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	newRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(8)})
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(4)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}

	callbackErr := errors.New("temporary lookup key failure")
	selectorCalls := 0
	selector := FunctionValue(&NativeFunction{
		Name:       "FailOnceLookupKey",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			if selectorCalls == 2 {
				return Value{}, callbackErr
			}
			value, found := args[0].Field("id")
			if !found {
				return Value{}, errors.New("id field missing")
			}
			return value, nil
		},
	})
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), []Value{ListValue(oldRow, newRow)}, selector)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); ok || !errors.Is(nextErr, callbackErr) {
		t.Fatalf("first Next=(ok=%v, err=%v), want lookup selector error", ok, nextErr)
	}
	if selectorCalls != 2 {
		t.Fatalf("selector calls after error=%d, want source and lookup calls", selectorCalls)
	}

	got, ok, nextErr := iterator.Next(NewEvaluationContext())
	if nextErr != nil || !ok {
		t.Fatalf("retry Next=(ok=%v, err=%v), want replacement", ok, nextErr)
	}
	id, found, fieldErr := got.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "8" {
		t.Fatalf("replacement id=%v found=%v err=%v, want 8", id, found, fieldErr)
	}
	if selectorCalls != 3 {
		t.Fatalf("selector calls after retry=%d, want 3 (successful source selector must not repeat)", selectorCalls)
	}
}

// A completed Close owns the iterator's stable result; a later caller cancellation must not mask it.
func TestMatchingRowsClosedResultPrecedesLaterCancellation(t *testing.T) {
	sourceRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{sourceRow})
	if err != nil {
		t.Fatal(err)
	}
	result, err := table.ReplaceMatchingRowsLazy(NewEvaluationContext(), nil, NullValue())
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	if row, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok || row.IsValid() || nextErr != nil {
		t.Fatalf("Next after Close with canceled context = (rowValid=%t, ok=%t, err=%v), want clean closed result", row.IsValid(), ok, nextErr)
	}
}

func TestMatchingRowsComparerRejectsNonLogicalResult(t *testing.T) {
	comparer := FunctionValue(&NativeFunction{
		Name:       "NonLogicalComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return TextValue("not logical"), nil
		},
	})
	_, err := invokeMatchingRowsComparer(comparer, NullValue(), NullValue(), NewEvaluationContext())
	if err == nil || err.Error() != "equationCriteria comparer must return a logical value" {
		t.Fatalf("comparer error = %v, want non-logical result validation", err)
	}
}

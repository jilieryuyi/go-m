package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateListExpressionWithSource(t *testing.T, expression string, source Value) Value {
	t.Helper()
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", expression, diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", source); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().EvaluateWithContext(program.Expression, env, NewEvaluationContext())
	if err != nil {
		t.Fatalf("evaluate %q: %v", expression, err)
	}
	return value
}

func TestListStreamingFiltersAreDemandDriven(t *testing.T) {
	values := []Value{NullValue(), NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)}
	calls := 0
	sourceGenerator := &listGeneratorData{}
	sourceGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= int64(len(values)) {
			return Value{}, false, nil
		}
		return values[index], true, nil
	}
	source := Value{kind: KindList, listGenerator: sourceGenerator}

	removed := evaluateListExpressionWithSource(t, "List.RemoveNulls(source)", source)
	if calls != 0 {
		t.Fatalf("RemoveNulls consumed source at construction: %d calls", calls)
	}
	first, err := removed.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("RemoveNulls first = %s, err=%v; want 1", first.String(), err)
	}
	if calls != 2 {
		t.Fatalf("RemoveNulls calls after first output = %d, want 2", calls)
	}

	selected := evaluateListExpressionWithSource(t, "List.Select(source, each _ > 1)", source)
	selectedFirst, err := selected.ListItem(NewEvaluationContext(), 0)
	if err != nil || selectedFirst.String() != "2" {
		t.Fatalf("Select first = %s, err=%v; want 2", selectedFirst.String(), err)
	}
	if calls != 3 {
		t.Fatalf("Select should reuse cached prefix and read only the first matching item; cumulative calls = %d, want 3", calls)
	}
}

func TestListDistinctStreamsStableUniquePrefix(t *testing.T) {
	values := []Value{NumberFromInt64(1), NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(2), NumberFromInt64(3)}
	calls := 0
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		calls++
		if index >= int64(len(values)) {
			return Value{}, false, nil
		}
		return values[index], true, nil
	}
	distinct := evaluateListExpressionWithSource(t, "List.Distinct(source)", Value{kind: KindList, listGenerator: generator})
	if calls != 0 {
		t.Fatalf("Distinct consumed source at construction: %d calls", calls)
	}
	for index, want := range []string{"1", "2", "3"} {
		item, err := distinct.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || item.String() != want {
			t.Fatalf("Distinct item %d = %s, err=%v; want %s", index, item.String(), err, want)
		}
	}
	if calls != 5 {
		t.Fatalf("Distinct source calls = %d, want 5 (no EOF probe)", calls)
	}
}

func TestListStreamingFiltersResumeAfterTransientSourceFailure(t *testing.T) {
	for _, expression := range []string{"List.RemoveNulls(source)", "List.Select(source, each true)", "List.Distinct(source)"} {
		t.Run(expression, func(t *testing.T) {
			calls := 0
			failed := false
			generator := &listGeneratorData{}
			generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				calls++
				if index == 1 && !failed {
					failed = true
					return Value{}, false, ErrEvaluationRowLimit
				}
				switch index {
				case 0:
					return NumberFromInt64(10), true, nil
				case 1:
					return NumberFromInt64(20), true, nil
				default:
					return Value{}, false, nil
				}
			}
			result := evaluateListExpressionWithSource(t, expression, Value{kind: KindList, listGenerator: generator})
			first, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || first.String() != "10" {
				t.Fatalf("first item = %s, err=%v", first.String(), err)
			}
			if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrEvaluationRowLimit) {
				t.Fatalf("interrupted second item error = %v, want row budget error", err)
			}
			second, err := result.ListItem(NewEvaluationContext(), 1)
			if err != nil || second.String() != "20" {
				t.Fatalf("retried second item = %s, err=%v; want 20", second.String(), err)
			}
		})
	}
}

func TestListSelectRejectsNonLogicalPredicateLazily(t *testing.T) {
	generator := &listGeneratorData{}
	generator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 1 { return Value{}, false, nil }
		return NumberFromInt64(1), true, nil
	}
	result := evaluateListExpressionWithSource(t, `List.Select(source, each "not logical")`, Value{kind: KindList, listGenerator: generator})
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("predicate error = %v, want type mismatch", err)
	}
}

func TestListSelectRetainsInputWhenPredicateFailsTransiently(t *testing.T) {
	sourceCalls := 0
	sourceGenerator := &listGeneratorData{}
	sourceGenerator.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if index > 0 { return Value{}, false, nil }
		return NumberFromInt64(7), true, nil
	}
	predicateCalls := 0
	predicate := stdlibFunction("test.predicate", []string{"item"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		if predicateCalls == 1 { return Value{}, ErrEvaluationRowLimit }
		return LogicalValue(true), nil
	})
	selected, err := listSelectValue(Value{kind: KindList, listGenerator: sourceGenerator}, FunctionValue(predicate), NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if _, err := selected.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first predicate attempt = %v, want transient row-budget error", err)
	}
	item, err := selected.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "7" {
		t.Fatalf("retried selected item = %s, err=%v; want 7", item.String(), err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1; pending source item must not be reread", sourceCalls)
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls = %d, want 2", predicateCalls)
	}
}

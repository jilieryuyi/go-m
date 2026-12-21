package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestBoundedDynamicListViewsReleaseSourceAtEnd(t *testing.T) {
	for _, test := range []struct {
		name string
		expression string
		want []string
	}{
		{name: "FirstN", expression: "List.FirstN(source, 2)", want: []string{"1", "2"}},
		{name: "Take", expression: "List.Take(source, 2)", want: []string{"1", "2"}},
		{name: "Range", expression: "List.Range(source, 1, 2)", want: []string{"2", "3"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			sourceCalls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				sourceCalls++
				if index >= 5 { return Value{}, false, nil }
				return NumberFromInt64(index + 1), true, nil
			}
			result := evaluateListExpressionWithSource(t, test.expression, Value{kind: KindList, listGenerator: source})
			for index, want := range test.want {
				item, err := result.ListItem(NewEvaluationContext(), int64(index))
				if err != nil || item.String() != want {
					t.Fatalf("item %d = %s, err=%v; want %s", index, item.String(), err, want)
				}
			}
			if _, err := result.ListItem(NewEvaluationContext(), int64(len(test.want))); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("terminal read = %v, want EOF", err)
			}
			wantCalls := int64(len(test.want))
			if test.name == "Range" { wantCalls++ } // one skipped source item
			if int64(sourceCalls) != wantCalls {
				t.Fatalf("source producer calls = %d, want %d; bounded view must stop at its boundary", sourceCalls, wantCalls)
			}
		})
	}
}

func TestBoundedDynamicListViewsReleaseSourceAfterPermanentError(t *testing.T) {
	permanent := errors.New("source permanently failed")
	for _, expression := range []string{
		"List.FirstN(source, 3)",
		"List.Take(source, 3)",
		"List.Range(source, 0, 3)",
	} {
		t.Run(expression, func(t *testing.T) {
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(8), true, nil }
				return Value{}, false, permanent
			}
			result := evaluateListExpressionWithSource(t, expression, Value{kind: KindList, listGenerator: source})
			if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
				t.Fatalf("first item: %v", err)
			}
			if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, permanent) {
				t.Fatalf("permanent read = %v, want source failure", err)
			}
			if source.next != nil {
				t.Fatal("bounded view retained source producer after permanent failure")
			}
			if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, permanent) {
				t.Fatalf("memoized failure = %v, want source failure", err)
			}
		})
	}
}


func TestListFirstNConditionClosesSourceAfterPredicateStops(t *testing.T) {
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		return NumberFromInt64(index + 1), true, nil
	}
	predicateCalls := 0
	predicate := stdlibFunction("test.stop", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		predicateCalls++
		return LogicalValue(false), nil
	})
	result, err := listFirstNCondition(Value{kind: KindList, listGenerator: source}, FunctionValue(predicate), NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("first read = %v, want EOF after false predicate", err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("repeated read = %v, want memoized EOF", err)
	}
	if sourceCalls != 1 || predicateCalls != 1 {
		t.Fatalf("source calls=%d predicate calls=%d, want 1 and 1", sourceCalls, predicateCalls)
	}
}


func TestListFirstNConditionDoesNotRepeatPredicateAfterCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if index > 0 { return Value{}, false, nil }
		return NumberFromInt64(17), true, nil
	}
	predicateCalls := 0
	predicate := stdlibFunction("test.cancelAfterFirstN", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		predicateCalls++
		cancel()
		return LogicalValue(true), nil
	})
	result, err := listFirstNCondition(Value{kind: KindList, listGenerator: source}, FunctionValue(predicate), NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v, want context.Canceled", err)
	}
	item, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || item.String() != "17" {
		t.Fatalf("retry = %s, err=%v; want 17", item.String(), err)
	}
	if predicateCalls != 1 || sourceCalls != 1 {
		t.Fatalf("predicate calls=%d source calls=%d, want 1 and 1", predicateCalls, sourceCalls)
	}
}

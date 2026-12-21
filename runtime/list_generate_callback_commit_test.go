package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListGenerateCommitsSuccessfulConditionBeforeOwnerCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	conditionCalls := 0
	nextCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		if conditionCalls == 2 {
			cancel()
		}
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		return NumberFromInt64(2), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := generated.ListItem(NewEvaluationContext(), 0); err != nil || got.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", got.String(), err)
	}
	canceled := NewEvaluationContextWithLimits(hostContext, 10, 1024)
	if _, err := generated.ListItem(canceled, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled condition error = %v, want context.Canceled", err)
	}
	if got, err := generated.ListItem(NewEvaluationContext(), 1); err != nil || got.String() != "2" {
		t.Fatalf("retried second item = %s, err=%v; want 2", got.String(), err)
	}
	if conditionCalls != 2 {
		t.Fatalf("condition calls = %d, want 2; successful decision must not repeat", conditionCalls)
	}
	if nextCalls != 1 {
		t.Fatalf("next calls = %d, want 1", nextCalls)
	}
}

func TestListGenerateCommitsSuccessfulSelectorBeforeOwnerCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	conditionCalls := 0
	selectorCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(7), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(8), nil
	}))
	selector := FunctionValue(stdlibFunction("test.selector", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		selectorCalls++
		cancel()
		return NumberFromInt64(70), nil
	}))
	generated, err := listGenerateValue([]Value{initial, condition, next, selector}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	canceled := NewEvaluationContextWithLimits(hostContext, 10, 1024)
	if _, err := generated.ListItem(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled selector error = %v, want context.Canceled", err)
	}
	got, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "70" {
		t.Fatalf("retried selected item = %s, err=%v; want committed selector result 70", got.String(), err)
	}
	if conditionCalls != 1 {
		t.Fatalf("condition calls = %d, want 1", conditionCalls)
	}
	if selectorCalls != 1 {
		t.Fatalf("selector calls = %d, want 1; successful projection must not repeat", selectorCalls)
	}
}

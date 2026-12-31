package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListGenerateCommitsSuccessfulNextBeforeOwnerCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	defer cancel()

	nextCalls := 0
	conditionCalls := 0
	initial := FunctionValue(stdlibFunction("test.initial", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		return NumberFromInt64(1), nil
	}))
	condition := FunctionValue(stdlibFunction("test.condition", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		conditionCalls++
		return LogicalValue(true), nil
	}))
	next := FunctionValue(stdlibFunction("test.next", []string{"state"}, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
		nextCalls++
		if nextCalls == 1 {
			cancel()
		}
		return NumberFromInt64(2), nil
	}))

	generated, err := listGenerateValue([]Value{initial, condition, next}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	first, err := generated.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first item = %s, err=%v; want 1", first.String(), err)
	}

	canceled := NewEvaluationContextWithLimits(hostContext, 10, 1024)
	if _, err := generated.ListItem(canceled, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled next transition error = %v, want context.Canceled", err)
	}

	second, err := generated.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("retried second item = %s, err=%v; want committed state 2", second.String(), err)
	}
	if nextCalls != 1 {
		t.Fatalf("next callback calls = %d, want 1; successful state transition must not repeat", nextCalls)
	}
	if conditionCalls != 2 {
		t.Fatalf("condition callback calls = %d, want 2 (initial state and resumed state)", conditionCalls)
	}
}

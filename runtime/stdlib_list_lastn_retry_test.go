package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestListLastNConditionIsLazyAndResumesAfterPredicateCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	predicateCalls := 0
	predicate := stdlibFunction("test.lastN", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		if predicateCalls == 1 {
			cancel()
		}
		return LogicalValue(number.Num().Int64() >= 2), nil
	})

	result, err := listLastNCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if predicateCalls != 0 {
		t.Fatalf("predicate ran eagerly: %d calls", predicateCalls)
	}

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v, want context.Canceled", err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation = %d, want 1", predicateCalls)
	}

	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first suffix item = %s, err=%v; want 2", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "3" {
		t.Fatalf("second suffix item = %s, err=%v; want 3", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after suffix = %v, want EOF", err)
	}
	if predicateCalls != 3 {
		t.Fatalf("predicate calls = %d, want 3; completed callback must not repeat", predicateCalls)
	}
}

func TestListLastNConditionMemoizesPermanentPredicateError(t *testing.T) {
	permanent := errors.New("permanent LastN predicate failure")
	predicateCalls := 0
	predicate := stdlibFunction("test.lastNFailure", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		predicateCalls++
		return Value{}, permanent
	})
	result, err := listLastNCondition(ListValue(NumberFromInt64(1)), FunctionValue(predicate), NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent predicate failure", attempt, err)
		}
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls = %d, want 1 after memoized permanent failure", predicateCalls)
	}
}

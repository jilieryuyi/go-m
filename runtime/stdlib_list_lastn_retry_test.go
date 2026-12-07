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


func TestListLastNCountDefersDynamicLengthAndRetriesCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}

	result := listLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if sourceCalls != 0 {
		t.Fatalf("LastN materialized source eagerly: calls=%d", sourceCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read error = %v, want context.Canceled", err)
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls after cancellation = %d, want 1", sourceCalls)
	}

	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "3" {
		t.Fatalf("first suffix item = %s, err=%v; want 3", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "4" {
		t.Fatalf("second suffix item = %s, err=%v; want 4", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after suffix = %v, want EOF", err)
	}
	if sourceCalls != 5 {
		t.Fatalf("source calls = %d, want 5 (canceled attempt, three items, EOF)", sourceCalls)
	}
}

func TestListLastNCountMemoizesPermanentLengthFailure(t *testing.T) {
	permanent := errors.New("permanent LastN source failure")
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		sourceCalls++
		return Value{}, false, permanent
	}
	result := listLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent source error", attempt, err)
		}
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1 after terminal error memoization", sourceCalls)
	}
}


func TestListRemoveLastNCountMemoizesPermanentLengthFailure(t *testing.T) {
	permanent := errors.New("permanent RemoveLastN source failure")
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
		sourceCalls++
		return Value{}, false, permanent
	}
	result, err := listRemoveLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, permanent) {
			t.Fatalf("attempt %d error = %v, want permanent source error", attempt, err)
		}
	}
	if sourceCalls != 1 {
		t.Fatalf("source calls = %d, want 1 after terminal error memoization", sourceCalls)
	}
}

func TestListRemoveLastNCountIsLazyAndResumesCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 4 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	result, err := listRemoveLastNCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if sourceCalls != 0 {
		t.Fatalf("RemoveLastN materialized source eagerly: calls=%d", sourceCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first read error = %v, want context.Canceled", err)
	}
	retry := NewEvaluationContext()
	first, err := result.ListItem(retry, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first retained item = %s, err=%v; want 1", first.String(), err)
	}
	second, err := result.ListItem(retry, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("second retained item = %s, err=%v; want 2", second.String(), err)
	}
	if _, err := result.ListItem(retry, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after retained prefix = %v, want EOF", err)
	}
}


func TestListSkipConditionResumesAfterPredicateCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	predicateCalls := 0
	predicate := stdlibFunction("test.skip", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		if predicateCalls == 1 {
			cancel()
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if predicateCalls != 0 {
		t.Fatalf("predicate ran eagerly: %d calls", predicateCalls)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v, want context.Canceled", err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls after cancellation = %d, want 1", predicateCalls)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first retained item = %s, err=%v; want 2", first.String(), err)
	}
	second, err := result.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "3" {
		t.Fatalf("second retained item = %s, err=%v; want 3", second.String(), err)
	}
	if predicateCalls != 1 {
		t.Fatalf("predicate calls = %d, want 1 after skip boundary", predicateCalls)
	}
}

func TestListSkipConditionKeepsFirstPredicateFalseItem(t *testing.T) {
	predicateCalls := 0
	predicate := stdlibFunction("test.skipFalse", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		predicateCalls++
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	for index, want := range []string{"2", "3"} {
		got, err := result.ListItem(NewEvaluationContext(), int64(index))
		if err != nil || got.String() != want {
			t.Fatalf("item %d = %s, err=%v; want %s", index, got.String(), err, want)
		}
	}
	if predicateCalls != 2 {
		t.Fatalf("predicate calls = %d, want 2 (stop at first false)", predicateCalls)
	}
}


func TestListSkipCountRetriesCancellationAfterSourceItemProduction(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sourceCalls := 0
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		if index >= 3 {
			return Value{}, false, nil
		}
		return NumberFromInt64(index + 1), true, nil
	}
	result, err := listSkipCountView(Value{kind: KindList, listGenerator: source}, 1, NewEvaluationContext(), "List.Skip")
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v, want context.Canceled", err)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "2" {
		t.Fatalf("first item after retry = %s, err=%v; want 2", first.String(), err)
	}
	if sourceCalls != 2 {
		t.Fatalf("source calls = %d, want 2 (memoized canceled item plus next item)", sourceCalls)
	}
}

func TestListFirstNConditionAcceptsNilGeneratorContext(t *testing.T) {
	predicate := stdlibFunction("test.firstNNilContext", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
		return LogicalValue(true), nil
	})
	result, err := listFirstNCondition(ListValue(NumberFromInt64(7)), FunctionValue(predicate), NewEvaluationContext())
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	item, ok, err := result.listGenerator.next(nil, 0)
	if err != nil || !ok || item.String() != "7" {
		t.Fatalf("next(nil) = %s, %v, %v; want 7, true, nil", item.String(), ok, err)
	}
}

func TestListSkipConditionAcceptsNilGeneratorContext(t *testing.T) {
	predicate := stdlibFunction("test.skipNilContext", []string{"item"}, nil, func(arguments []Value, _ *EvaluationContext) (Value, error) {
		number, ok := arguments[0].Number()
		if !ok {
			return Value{}, ErrTypeMismatch
		}
		return LogicalValue(number.Num().Int64() < 2), nil
	})
	result, err := listSkipCondition(
		ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		FunctionValue(predicate),
		NewEvaluationContext(),
		"List.Skip",
	)
	if err != nil {
		t.Fatalf("construct: %v", err)
	}
	item, ok, err := result.listGenerator.next(nil, 0)
	if err != nil || !ok || item.String() != "2" {
		t.Fatalf("next(nil) = %s, %v, %v; want 2, true, nil", item.String(), ok, err)
	}
}


func TestListStreamingSliceAdaptersRetryCancellation(t *testing.T) {
	tests := []struct {
		name string
		args func(Value) []Value
		want string
	}{
		{name: "FirstN", functionName: "List.FirstN", args: func(source Value) []Value { return []Value{source, NumberFromInt64(2)} }, want: "1"},
		{name: "Take", functionName: "List.Take", args: func(source Value) []Value { return []Value{source, NumberFromInt64(2)} }, want: "1"},
		{name: "RangeOffset", functionName: "List.Range", args: func(source Value) []Value { return []Value{source, NumberFromInt64(1), NumberFromInt64(2)} }, want: "2"},
	}
	functions := listSliceFunctions()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var implementation ContextualNativeImplementation
			for _, function := range functions {
				if function.Name == test.functionName {
					implementation = function.Contextual
					break
				}
			}
			if implementation == nil {
				t.Fatalf("List.%s implementation not found", test.name)
			}

			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			sourceCalls := 0
			cancelOnce := true
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				sourceCalls++
				if cancelOnce {
					cancelOnce = false
					cancel()
				}
				if index >= 4 {
					return Value{}, false, nil
				}
				return NumberFromInt64(index + 1), true, nil
			}
			result, err := implementation(test.args(Value{kind: KindList, listGenerator: source}), NewEvaluationContext())
			if err != nil {
				t.Fatalf("construct: %v", err)
			}
			if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled read = %v, want context.Canceled", err)
			}
			if sourceCalls != 1 {
				t.Fatalf("source calls after cancellation = %d, want 1", sourceCalls)
			}
			item, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || item.String() != test.want {
				t.Fatalf("first item after retry = %s, err=%v; want %s", item.String(), err, test.want)
			}
			if sourceCalls < 2 {
				t.Fatalf("source calls after retry = %d, want at least 2", sourceCalls)
			}
		})
	}
}

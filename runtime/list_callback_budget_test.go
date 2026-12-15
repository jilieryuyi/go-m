package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"unsafe"
)

func TestListTransformPipelineBudgetsCallbackArgumentBeforeInvocation(t *testing.T) {
	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "BudgetedPipelineTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	value := listTransformPipelineValue(ListValue(NumberFromInt64(3)), []Value{transform})

	// The admitted tuple takes one Value slot and registering the computed
	// result in the generator cache takes a second.
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited transform error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("callback calls after rejected argument tuple = %d, want 0", calls)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected argument tuple = %d, want 0", got)
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	item, err := value.ListItem(admitted, 0)
	if err != nil || item.String() != "3" {
		t.Fatalf("transform result = %v, %v; want 3", item, err)
	}
	if calls != 1 {
		t.Fatalf("callback calls after admitted tuple = %d, want 1", calls)
	}
	if got := admitted.BytesConsumed(); got != 2*valueBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, 2*valueBytes)
	}
}

func TestListTransformManyBudgetsBothCallbackArgumentTuplesAndRetries(t *testing.T) {
	collectionCalls, resultCalls := 0, 0
	collection := FunctionValue(&NativeFunction{
		Name: "BudgetedTransformManyCollection",
		Parameters: []NativeParameter{{Name: "outer"}},
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			collectionCalls++
			return ListValue(NumberFromInt64(8)), nil
		},
	})
	selector := FunctionValue(&NativeFunction{
		Name: "BudgetedTransformManySelector",
		Parameters: []NativeParameter{{Name: "outer"}, {Name: "inner"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			resultCalls++
			return args[1], nil
		},
	})
	value := listTransformManyValue(ListValue(NumberFromInt64(1)), collection, selector, nil)

	// The collection callback consumes one Value slot. The result callback
	// needs two more slots, so a budget one byte below three slots rejects it.
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 3*valueBytes-1)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited TransformMany error = %v, want byte-limit error", err)
	}
	if collectionCalls != 1 || resultCalls != 0 {
		t.Fatalf("callback counts after rejection = %d/%d, want 1/0", collectionCalls, resultCalls)
	}
	if got := limited.BytesConsumed(); got != valueBytes {
		t.Fatalf("bytes consumed after rejected result tuple = %d, want %d", got, valueBytes)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 3*valueBytes)
	item, err := value.ListItem(retry, 0)
	if err != nil || item.String() != "8" {
		t.Fatalf("retried TransformMany item = %v, %v; want 8", item, err)
	}
	if collectionCalls != 1 || resultCalls != 1 {
		t.Fatalf("callback counts after retry = %d/%d, want 1/1", collectionCalls, resultCalls)
	}
	if got := retry.BytesConsumed(); got != 3*valueBytes {
		t.Fatalf("retry bytes consumed = %d, want %d", got, 3*valueBytes)
	}
}

func TestListViewTransformBudgetsCallbackArgument(t *testing.T) {
	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "BudgetedViewTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	value := listViewValue(ListValue(NumberFromInt64(4)), 0, 1, 1, &transform)
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited view transform error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("view callback calls after rejection = %d, want 0", calls)
	}
	admitted := NewEvaluationContextWithLimits(nil, 10, valueBytes)
	item, err := value.ListItem(admitted, 0)
	if err != nil || item.String() != "4" {
		t.Fatalf("view transform result = %v, %v; want 4", item, err)
	}
	if calls != 1 {
		t.Fatalf("view callback calls = %d, want 1", calls)
	}
}


func TestListPredicateAndAccumulatorCallbacksReserveArgumentsFirst(t *testing.T) {
	predicateCalls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "BudgetedMatchesPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			predicateCalls++
			return LogicalValue(true), nil
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	predicateContext := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := listMatchesValue(ListValue(NumberFromInt64(1)), predicate, predicateContext, true); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Matches error = %v, want byte-limit error", err)
	}
	if predicateCalls != 0 || predicateContext.BytesConsumed() != 0 {
		t.Fatalf("Matches callback/bytes = %d/%d, want 0/0", predicateCalls, predicateContext.BytesConsumed())
	}

	accumulatorCalls := 0
	accumulator := FunctionValue(&NativeFunction{
		Name: "BudgetedAccumulate",
		Parameters: []NativeParameter{{Name: "state"}, {Name: "item"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			accumulatorCalls++
			return args[0], nil
		},
	})
	accumulatorContext := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes-1)
	if _, err := listAccumulateValue(ListValue(NumberFromInt64(1)), NumberFromInt64(0), accumulator, accumulatorContext); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Accumulate error = %v, want byte-limit error", err)
	}
	if accumulatorCalls != 0 || accumulatorContext.BytesConsumed() != 0 {
		t.Fatalf("Accumulate callback/bytes = %d/%d, want 0/0", accumulatorCalls, accumulatorContext.BytesConsumed())
	}
}


func TestListEquationCriteriaCallbacksReserveArgumentsFirst(t *testing.T) {
	valueBytes := int64(unsafe.Sizeof(Value{}))
	selectorCalls := 0
	selector := FunctionValue(&NativeFunction{
		Name: "BudgetedEquationSelector",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			return args[0], nil
		},
	})
	selectorContext := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := listSelectEquationKey(NumberFromInt64(1), selector, selectorContext, "List.PositionOf"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("key selector error = %v, want byte-limit error", err)
	}
	if selectorCalls != 0 || selectorContext.BytesConsumed() != 0 {
		t.Fatalf("selector callback/bytes = %d/%d, want 0/0", selectorCalls, selectorContext.BytesConsumed())
	}

	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "BudgetedEquationComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			return LogicalValue(true), nil
		},
	})
	comparerContext := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes-1)
	if _, err := listCompareEquationKeys(NumberFromInt64(1), NumberFromInt64(1), comparer, comparerContext, "List.PositionOf", true); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("comparer error = %v, want byte-limit error", err)
	}
	if comparerCalls != 0 || comparerContext.BytesConsumed() != 0 {
		t.Fatalf("comparer callback/bytes = %d/%d, want 0/0", comparerCalls, comparerContext.BytesConsumed())
	}
}


func TestListFirstNConditionBudgetsPredicateArgumentsAndRetries(t *testing.T) {
	calls := 0
	predicate := FunctionValue(&NativeFunction{
		Name: "BudgetedFirstNPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return LogicalValue(true), nil
		},
	})
	value, err := listFirstNCondition(ListValue(NumberFromInt64(5)), predicate, nil)
	if err != nil {
		t.Fatal(err)
	}
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("FirstN item error = %v, want byte-limit error", err)
	}
	if calls != 0 || limited.BytesConsumed() != 0 {
		t.Fatalf("FirstN callback/bytes after rejection = %d/%d, want 0/0", calls, limited.BytesConsumed())
	}
	retry := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	item, err := value.ListItem(retry, 0)
	if err != nil || item.String() != "5" {
		t.Fatalf("FirstN retry item = %v, %v; want 5", item, err)
	}
	if calls != 1 || retry.BytesConsumed() != 2*valueBytes {
		t.Fatalf("FirstN callback/bytes after retry = %d/%d, want 1/%d", calls, retry.BytesConsumed(), 2*valueBytes)
	}
}


func TestReserveCallbackArgumentBytesRejectsOverflowAtomically(t *testing.T) {
	context := NewEvaluationContextWithLimits(nil, 10, int64(^uint64(0)>>1))
	if err := reserveCallbackArgumentBytes(context, int64(^uint64(0)>>1), "overflow regression"); err == nil {
		t.Fatal("expected argument byte-size overflow")
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after overflow = %d, want 0", got)
	}
}

func TestThreeArgumentCallbackHelperRejectsBeforeInvocation(t *testing.T) {
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "BudgetedThreeArgumentCallback",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}, {Name: "third"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if len(args) != 3 {
				t.Fatalf("callback arguments = %d, want 3", len(args))
			}
			return args[0], nil
		},
	})
	slotBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes-1)
	if _, err := invokeHostFunctionWithBudgetedArgs3(callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), limited, "three argument regression"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited callback error = %v, want byte-limit error", err)
	}
	if calls != 0 || limited.BytesConsumed() != 0 {
		t.Fatalf("callback calls/bytes after rejection = %d/%d, want 0/0", calls, limited.BytesConsumed())
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	got, err := invokeHostFunctionWithBudgetedArgs3(callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), admitted, "three argument regression")
	if err != nil || got.String() != "1" {
		t.Fatalf("admitted callback result = %v, %v; want 1", got, err)
	}
	if calls != 1 || admitted.BytesConsumed() != 3*slotBytes {
		t.Fatalf("callback calls/bytes after admission = %d/%d, want 1/%d", calls, admitted.BytesConsumed(), 3*slotBytes)
	}
}

func TestMFunctionThreeArgumentCallbackBudgetIsAtomic(t *testing.T) {
	program, diagnostics := parser.Parse("(a, b, c) => a + b + c")
	if len(diagnostics) != 0 {
		t.Fatalf("parse callback: %v", diagnostics)
	}
	callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluate callback: %v", err)
	}
	if callback.Kind() != KindFunction {
		t.Fatalf("callback kind = %v, want function", callback.Kind())
	}

	slotBytes := int64(unsafe.Sizeof(Value{}))
	first, second, third := NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)
	limited := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes-1)
	if _, err := invokeMFunctionWithBudgetedArgs3(callback, first, second, third, limited, "M three-argument callback"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited callback error = %v, want byte-limit error", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected tuple = %d, want 0", got)
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	result, err := invokeMFunctionWithBudgetedArgs3(callback, first, second, third, admitted, "M three-argument callback")
	if err != nil {
		t.Fatalf("admitted callback: %v", err)
	}
	if got := result.String(); got != "6" {
		t.Fatalf("callback result = %s, want 6", got)
	}
	if got := admitted.BytesConsumed(); got != 3*slotBytes {
		t.Fatalf("bytes consumed = %d, want %d", got, 3*slotBytes)
	}
}

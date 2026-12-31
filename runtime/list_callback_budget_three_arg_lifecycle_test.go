package runtime

import (
	"errors"
	"fmt"
	"testing"
	"unsafe"

	"github.com/jilieryuyi/go-m/parser"
)

func TestBudgetedThreeArgumentHostCallbackErrorRetainsArgumentAccounting(t *testing.T) {
	sentinel := errors.New("three-argument callback failure")
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "FailingThreeArgumentBudgetedCallback",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}, {Name: "third"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			return Value{}, sentinel
		},
	})
	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	_, err := invokeHostFunctionWithBudgetedArgs3(
		callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3),
		context, "three-argument error probe",
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("callback error = %v, want sentinel in error chain", err)
	}
	if calls != 1 {
		t.Fatalf("callback calls = %d, want 1", calls)
	}
	if got, want := context.BytesConsumed(), 3*slotBytes; got != want {
		t.Fatalf("bytes consumed after callback error = %d, want %d", got, want)
	}
}

func TestBudgetedThreeArgumentHostCallbackPanicRetainsArgumentAccounting(t *testing.T) {
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "PanickingThreeArgumentBudgetedCallback",
		Parameters: []NativeParameter{{Name: "first"}, {Name: "second"}, {Name: "third"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			panic("three-argument callback panic probe")
		},
	})
	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Fatal("expected panic to propagate to the operator boundary")
		}
		if calls != 1 {
			t.Errorf("callback calls = %d, want 1", calls)
		}
		if got, want := context.BytesConsumed(), 3*slotBytes; got != want {
			t.Errorf("bytes consumed after panic = %d, want %d", got, want)
		}
	}()
	_, _ = invokeHostFunctionWithBudgetedArgs3(
		callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3),
		context, "three-argument panic probe",
	)
}


func TestBudgetedThreeArgumentMCallbackErrorRetainsArgumentAccounting(t *testing.T) {
	program, diagnostics := parser.Parse("(first, second, third) => missingCallbackName")
	if len(diagnostics) != 0 {
		t.Fatalf("parse callback: %v", diagnostics)
	}
	callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluate callback: %v", err)
	}

	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	_, err = invokeMFunctionWithBudgetedArgs3(
		callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3),
		context, "three-argument M callback error probe",
	)
	if err == nil {
		t.Fatal("expected unresolved-name evaluation error")
	}
	if got, want := context.BytesConsumed(), 3*slotBytes; got != want {
		t.Fatalf("bytes consumed after M callback error = %d, want %d", got, want)
	}
}

func TestBudgetedThreeArgumentMCallbackRejectsBeforeInvocation(t *testing.T) {
	program, diagnostics := parser.Parse("(first, second, third) => first + second + third")
	if len(diagnostics) != 0 {
		t.Fatalf("parse callback: %v", diagnostics)
	}
	callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluate callback: %v", err)
	}

	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes-1)
	_, err = invokeMFunctionWithBudgetedArgs3(
		callback, NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3),
		context, "three-argument M callback admission probe",
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("admission error = %v, want byte-limit error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected M callback = %d, want 0", got)
	}
}


func TestBudgetedCallbackAdmissionIsAtomicAcrossTupleWidths(t *testing.T) {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	for _, width := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("width_%d", width), func(t *testing.T) {
			calls := 0
			context := NewEvaluationContextWithLimits(nil, 10, int64(width)*slotBytes-1)
			args := make([]Value, width)
			for i := range args {
				args[i] = NumberFromInt64(int64(i + 1))
			}
			_, err := invokeBudgetedCallback(args, context, "tuple-width admission probe", func([]Value, *EvaluationContext) (Value, error) {
				calls++
				return NullValue(), nil
			})
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("admission error = %v, want byte-limit error", err)
			}
			if calls != 0 {
				t.Fatalf("callback calls = %d, want 0", calls)
			}
			if got := context.BytesConsumed(); got != 0 {
				t.Fatalf("bytes consumed after rejected tuple = %d, want 0", got)
			}
		})
	}
}

func TestBudgetedCallbackRetainsChargeAcrossFailureForAllTupleWidths(t *testing.T) {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	sentinel := errors.New("budgeted callback failure")
	for _, width := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("width_%d", width), func(t *testing.T) {
			calls := 0
			context := NewEvaluationContextWithLimits(nil, 10, int64(width)*slotBytes)
			args := make([]Value, width)
			_, err := invokeBudgetedCallback(args, context, "tuple-width failure probe", func(got []Value, _ *EvaluationContext) (Value, error) {
				calls++
				if len(got) != width {
					t.Fatalf("callback argument count = %d, want %d", len(got), width)
				}
				return Value{}, sentinel
			})
			if !errors.Is(err, sentinel) {
				t.Fatalf("callback error = %v, want sentinel in error chain", err)
			}
			if calls != 1 {
				t.Fatalf("callback calls = %d, want 1", calls)
			}
			if got, want := context.BytesConsumed(), int64(width)*slotBytes; got != want {
				t.Fatalf("bytes consumed after callback failure = %d, want %d", got, want)
			}
		})
	}
}


func TestBudgetedCallbackNestedInvocationsAccumulateOneContext(t *testing.T) {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 3*slotBytes)
	innerCalls := 0
	outerCalls := 0

	_, err := invokeBudgetedCallback([]Value{NumberFromInt64(1)}, context, "outer callback", func(_ []Value, ctx *EvaluationContext) (Value, error) {
		outerCalls++
		_, innerErr := invokeBudgetedCallback([]Value{NumberFromInt64(2), NumberFromInt64(3)}, ctx, "nested callback", func(args []Value, _ *EvaluationContext) (Value, error) {
			innerCalls++
			if len(args) != 2 {
				t.Fatalf("nested callback argument count = %d, want 2", len(args))
			}
			return NullValue(), nil
		})
		return NullValue(), innerErr
	})
	if err != nil {
		t.Fatalf("nested callback invocation: %v", err)
	}
	if outerCalls != 1 || innerCalls != 1 {
		t.Fatalf("callback counts = outer:%d inner:%d, want 1 each", outerCalls, innerCalls)
	}
	if got, want := context.BytesConsumed(), 3*slotBytes; got != want {
		t.Fatalf("nested callback bytes consumed = %d, want %d", got, want)
	}
}

func TestBudgetedCallbackNestedAdmissionFailurePreservesOuterCharge(t *testing.T) {
	slotBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 2*slotBytes)
	innerCalls := 0

	_, err := invokeBudgetedCallback([]Value{NumberFromInt64(1)}, context, "outer callback", func(_ []Value, ctx *EvaluationContext) (Value, error) {
		_, innerErr := invokeBudgetedCallback([]Value{NumberFromInt64(2), NumberFromInt64(3)}, ctx, "nested callback", func([]Value, *EvaluationContext) (Value, error) {
			innerCalls++
			return NullValue(), nil
		})
		return NullValue(), innerErr
	})
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("nested admission error = %v, want byte-limit error", err)
	}
	if innerCalls != 0 {
		t.Fatalf("nested callback calls = %d, want 0", innerCalls)
	}
	if got, want := context.BytesConsumed(), slotBytes; got != want {
		t.Fatalf("bytes consumed after nested rejection = %d, want outer charge %d", got, want)
	}
}

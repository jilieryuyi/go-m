package runtime

import (
	"errors"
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

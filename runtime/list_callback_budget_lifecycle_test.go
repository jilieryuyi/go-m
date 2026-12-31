package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestBudgetedHostCallbackErrorRetainsArgumentAccounting(t *testing.T) {
	sentinel := errors.New("host callback failure")
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "FailingBudgetedHostCallback",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			return Value{}, sentinel
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	_, err := invokeHostFunctionWithBudgetedArgs2(callback, NumberFromInt64(1), NumberFromInt64(2), context, "budgeted error probe")
	if !errors.Is(err, sentinel) {
		t.Fatalf("callback error = %v, want sentinel in error chain", err)
	}
	if calls != 1 { t.Fatalf("callback calls = %d, want 1", calls) }
	if got, want := context.BytesConsumed(), 2*valueBytes; got != want {
		t.Fatalf("bytes consumed after callback error = %d, want %d", got, want)
	}
}

func TestBudgetedHostCallbackPanicDoesNotCorruptArgumentAccounting(t *testing.T) {
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "PanickingBudgetedHostCallback",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func([]Value) (Value, error) {
			calls++
			panic("callback panic probe")
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	context := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Fatal("expected the low-level invocation helper to preserve panic for its operator boundary")
		}
		if calls != 1 { t.Errorf("callback calls = %d, want 1", calls) }
		if got, want := context.BytesConsumed(), 2*valueBytes; got != want {
			t.Errorf("bytes consumed after panic = %d, want %d", got, want)
		}
	}()
	_, _ = invokeHostFunctionWithBudgetedArgs2(callback, NumberFromInt64(1), NumberFromInt64(2), context, "budgeted panic probe")
}

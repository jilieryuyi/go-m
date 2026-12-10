package runtime

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"
)

func TestBudgetedCallbackConcurrentAdmissionIsAtomic(t *testing.T) {
	const (
		attempts = 64
		admitted = 32
	)
	slotBytes := int64(unsafe.Sizeof(Value{}))
	evaluation := NewEvaluationContextWithLimits(nil, 100, int64(admitted)*slotBytes)

	var callbackCalls atomic.Int64
	callback := FunctionValue(&NativeFunction{
		Name:       "ConcurrentBudgetAdmission",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls.Add(1)
			return args[0], nil
		},
	})

	var wait sync.WaitGroup
	errorsByCall := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wait.Add(1)
		go func(value int64) {
			defer wait.Done()
			_, err := invokeHostFunctionWithBudgetedArg(
				callback,
				NumberFromInt64(value),
				evaluation,
				"concurrent budget admission",
			)
			errorsByCall <- err
		}(int64(i))
	}
	wait.Wait()
	close(errorsByCall)

	var accepted, rejected int
	for err := range errorsByCall {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrEvaluationByteLimit):
			rejected++
		default:
			t.Fatalf("unexpected concurrent invocation error: %v", err)
		}
	}
	if accepted != admitted || rejected != attempts-admitted {
		t.Fatalf("accepted/rejected = %d/%d, want %d/%d", accepted, rejected, admitted, attempts-admitted)
	}
	if got := callbackCalls.Load(); got != admitted {
		t.Fatalf("callback calls = %d, want %d", got, admitted)
	}
	if got, want := evaluation.BytesConsumed(), int64(admitted)*slotBytes; got != want {
		t.Fatalf("bytes consumed = %d, want %d", got, want)
	}
}

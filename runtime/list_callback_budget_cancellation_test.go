package runtime

import (
	"context"
	"errors"
	"testing"
	"unsafe"
)

func TestBudgetedHostCallbackPreCanceledContextRejectsBeforeHostCode(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()

	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name:       "MustNotRunAfterCancellation",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return NumberFromInt64(1), nil
		},
	})
	evaluation := NewEvaluationContextWithContext(host)
	_, err := invokeHostFunctionWithBudgetedArg(
		callback,
		NumberFromInt64(42),
		evaluation,
		"pre-canceled budgeted host callback",
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("invocation error = %v, want context.Canceled", err)
	}
	if calls != 0 {
		t.Fatalf("host callback calls = %d, want 0", calls)
	}
	if got, want := evaluation.BytesConsumed(), int64(unsafe.Sizeof(Value{})); got != want {
		t.Fatalf("bytes consumed after canceled invocation = %d, want admitted tuple charge %d", got, want)
	}
}

func TestBudgetedHostCallbackCancellationDuringCallbackPreservesCallbackError(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()

	sentinel := errors.New("host callback sentinel")
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name:       "CancelAndFail",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			cancel()
			return Value{}, sentinel
		},
	})
	evaluation := NewEvaluationContextWithContext(host)
	_, err := invokeHostFunctionWithBudgetedArg(
		callback,
		NumberFromInt64(42),
		evaluation,
		"canceling budgeted host callback",
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("invocation error = %v, want callback sentinel", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("callback error was replaced or joined with cancellation: %v", err)
	}
	if calls != 1 {
		t.Fatalf("host callback calls = %d, want 1", calls)
	}
	if got, want := evaluation.BytesConsumed(), int64(unsafe.Sizeof(Value{})); got != want {
		t.Fatalf("bytes consumed after callback cancellation = %d, want %d", got, want)
	}
	if err := checkInvocationCompletionContext(evaluation); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion context error = %v, want context.Canceled", err)
	}
}

package runtime

import (
	"errors"
	"testing"
)

func TestBudgetedTwoArgumentHostCallbackAdmissionAndRetry(t *testing.T) {
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "BudgetAdmissionProbe",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			calls++
			if len(args) != 2 { return Value{}, errors.New("callback received wrong arity") }
			return LogicalValue(true), nil
		},
	})
	left, right := NumberFromInt64(1), NumberFromInt64(2)
	limited := NewEvaluationContextWithLimits(nil, 10, 1)
	if _, err := invokeHostFunctionWithBudgetedArgs2(callback, left, right, limited, "test comparer"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited callback invocation error = %v, want byte budget limit", err)
	}
	if calls != 0 { t.Fatalf("callback calls after failed admission = %d, want 0", calls) }
	if got := limited.BytesConsumed(); got != 0 { t.Fatalf("limited context retained %d bytes, want 0", got) }

	retry := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	result, err := invokeHostFunctionWithBudgetedArgs2(callback, left, right, retry, "test comparer")
	if err != nil { t.Fatalf("callback retry: %v", err) }
	if value, ok := result.Logical(); !ok || !value { t.Fatalf("callback result = %v, want logical true", result) }
	if calls != 1 { t.Fatalf("callback calls after retry = %d, want exactly 1", calls) }
	if got := retry.BytesConsumed(); got == 0 { t.Fatal("successful callback did not account for temporary arguments") }
}

func TestCallbackArgumentReservationRejectsIntegerOverflow(t *testing.T) {
	evaluation := NewEvaluationContext()
	if err := reserveCallbackArgumentBytes(evaluation, int64(^uint64(0)>>1), "overflow probe"); err == nil {
		t.Fatal("expected argument byte-size overflow")
	}
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after overflow rejection = %d, want 0", got)
	}
}

func TestCallbackArgumentReservationIgnoresNonPositiveCounts(t *testing.T) {
	evaluation := NewEvaluationContext()
	for _, count := range []int64{0, -1, -64} {
		if err := reserveCallbackArgumentBytes(evaluation, count, "empty tuple"); err != nil {
			t.Fatalf("reserve count %d: %v", count, err)
		}
	}
	if got := evaluation.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed for non-positive tuple sizes = %d, want 0", got)
	}
}

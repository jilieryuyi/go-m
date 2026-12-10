package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestBudgetedTwoArgumentMCallbackAdmissionAndRetry(t *testing.T) {
	calls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "MBudgetAdmissionProbe",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			calls++
			if len(args) != 2 { return Value{}, errors.New("M callback received wrong arity") }
			return NumberFromInt64(0), nil
		},
	})
	left, right := NumberFromInt64(1), NumberFromInt64(2)
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes-1)
	if _, err := invokeMFunctionWithBudgetedArgs2(callback, left, right, limited, "test M comparer"); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited M callback error = %v, want byte budget limit", err)
	}
	if calls != 0 || limited.BytesConsumed() != 0 {
		t.Fatalf("M callback/bytes after rejected admission = %d/%d, want 0/0", calls, limited.BytesConsumed())
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	result, err := invokeMFunctionWithBudgetedArgs2(callback, left, right, retry, "test M comparer")
	if err != nil { t.Fatalf("M callback retry: %v", err) }
	if number, ok := result.Number(); !ok || number.Sign() != 0 {
		t.Fatalf("M callback result = %v, want numeric zero", result)
	}
	if calls != 1 || retry.BytesConsumed() != 2*valueBytes {
		t.Fatalf("M callback/bytes after retry = %d/%d, want 1/%d", calls, retry.BytesConsumed(), 2*valueBytes)
	}
}

func TestNestedJoinComparerPreservesCallbackErrorChain(t *testing.T) {
	sentinel := errors.New("sentinel comparer failure")
	comparer := FunctionValue(&NativeFunction{
		Name: "ErroringNestedJoinComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func([]Value) (Value, error) { return Value{}, sentinel },
	})
	left := mustRecord(t, RecordField{Name: "key", Value: TextValue("same")})
	right := mustRecord(t, RecordField{Name: "key", Value: TextValue("same")})
	_, err := tableRowsMatchWithComparers(left, right, []string{"key"}, []string{"key"}, []Value{comparer}, NewEvaluationContext())
	if !errors.Is(err, sentinel) { t.Fatalf("NestedJoin comparer error = %v, want sentinel in error chain", err) }
}

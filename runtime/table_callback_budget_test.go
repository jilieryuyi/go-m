package runtime

import (
	"errors"
	"testing"
)

func budgetProbeFunction(name string, calls *int, observedBytes *int64) Value {
	return FunctionValue(&NativeFunction{
		Name: name,
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(_ []Value, context *EvaluationContext) (Value, error) {
			*calls++
			if observedBytes != nil {
				*observedBytes = context.BytesConsumed()
			}
			return NumberFromInt64(0), nil
		},
	})
}

func TestTableGroupComparerReservesArgumentsBeforeCallback(t *testing.T) {
	calls := 0
	comparer := budgetProbeFunction("groupComparer", &calls, nil)
	ctx := NewEvaluationContextWithLimits(nil, 10, 2*int64(valueSlotSize())-1)
	_, err := tableGroupKeysEqual([]Value{TextValue("a")}, []Value{TextValue("b")}, comparer, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("group comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("group comparer calls = %d, want 0", calls)
	}
}

func TestNestedJoinComparerReservesArgumentsBeforeCallback(t *testing.T) {
	calls := 0
	comparer := budgetProbeFunction("joinComparer", &calls, nil)
	left := mustRecord(t, RecordField{Name: "key", Value: TextValue("a")})
	right := mustRecord(t, RecordField{Name: "key", Value: TextValue("b")})
	ctx := NewEvaluationContextWithLimits(nil, 10, 2*int64(valueSlotSize())-1)
	_, err := tableRowsMatchWithComparers(left, right, []string{"key"}, []string{"key"}, []Value{comparer}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("join comparer error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("join comparer calls = %d, want 0", calls)
	}
}

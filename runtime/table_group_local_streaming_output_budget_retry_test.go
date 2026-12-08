package runtime

import (
	"errors"
	"testing"
)

func TestLocalGroupRetainsCompletedResultWhenOutputRowBudgetIsExhausted(t *testing.T) {
	callbackCalls := 0
	aggregation := TableAggregation{
		Name: "total",
		Function: FunctionValue(&NativeFunction{
			Name: "P10997Aggregate",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				callbackCalls++
				return NumberFromInt64(73), nil
			},
		}),
	}
	input := mustRecord(t, RecordField{Name: "key", Value: TextValue("A")})
	iterator := &localGroupStreamingIterator{
		inner: &sliceTableIterator{rows: []Value{input}},
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		aggregations: []TableAggregation{aggregation},
	}
	defer iterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 0, 1<<20)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next=(ok=%t, err=%v), want output row budget failure", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after output admission failure=%d, want 1", callbackCalls)
	}
	if !iterator.resultReady || iterator.completedResult.Kind() != KindRecord {
		t.Fatalf("completed result checkpoint: ready=%t kind=%v, want a retained record", iterator.resultReady, iterator.completedResult.Kind())
	}

	retryContext := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	row, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("retry Next=(ok=%t, err=%v), want retained completed row", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after retry=%d, want exactly 1", callbackCalls)
	}
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found || key.String() != "\"A\"" {
		t.Fatalf("key=(%v, found=%t, err=%v), want A", key, found, err)
	}
	total, found, err := row.FieldWithContext("total", NewEvaluationContext())
	if err != nil || !found || total.String() != "73" {
		t.Fatalf("total=(%v, found=%t, err=%v), want 73", total, found, err)
	}
	if iterator.resultReady || iterator.active {
		t.Fatalf("published group checkpoint remains retained: resultReady=%t active=%t", iterator.resultReady, iterator.active)
	}
}

package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestLocalGroupRetainsCompletedAggregationWhenCallbackCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	callbackCalls := 0
	aggregation := TableAggregation{
		Name: "total",
		Function: FunctionValue(&NativeFunction{
			Name: "CancelAfterAggregate",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				callbackCalls++
				cancel()
				return NumberFromInt64(42), nil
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

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after aggregation callback", ok, err)
	}
	if !iterator.active || iterator.aggregationIndex != 0 || !iterator.hasPendingAggregationValue {
		t.Fatalf("aggregation checkpoint: active=%t index=%d pending=%t",
			iterator.active, iterator.aggregationIndex, iterator.hasPendingAggregationValue)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after cancellation = %d, want 1", callbackCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want completed group row", ok, err)
	}
	total, found, err := row.FieldWithContext("total", NewEvaluationContext())
	if err != nil || !found || total.String() != "42" {
		t.Fatalf("aggregate total = (%v, found=%t, err=%v), want 42", total, found, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after retry = %d, want exactly 1", callbackCalls)
	}
	if iterator.hasPendingAggregationValue || iterator.aggregationIndex != 1 {
		t.Fatalf("aggregation checkpoint after retry: pending=%t index=%d, want false/1",
			iterator.hasPendingAggregationValue, iterator.aggregationIndex)
	}
}

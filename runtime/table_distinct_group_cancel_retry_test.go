package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-176 exercises Distinct -> local streaming Group when an aggregation
// callback completes but cancels the consumer before its result is committed.
func TestDistinctGroupRetainsCompletedAggregationAcrossCancellation(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		retryTestRow(1),
		retryTestRow(1),
		retryTestRow(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := source.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	aggregationCalls := 0
	aggregation := TableAggregation{
		Name: "count",
		Function: FunctionValue(&NativeFunction{
			Name:       "CountDistinctGroup",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				aggregationCalls++
				if aggregationCalls == 1 {
					cancel()
				}
				return NumberFromInt64(1), nil
			},
		}),
	}
	grouped, err := distinct.GroupLocalStreaming([]string{"id"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := grouped.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host)); ok ||
		!errors.Is(nextErr, context.Canceled) {
		t.Fatalf("first Next: ok=%t err=%v, want cancellation after aggregation callback", ok, nextErr)
	}
	if aggregationCalls != 1 {
		t.Fatalf("aggregation calls after cancellation=%d, want 1", aggregationCalls)
	}

	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first group: ok=%t err=%v", ok, err)
	}
	id, foundID := first.Field("id")
	count, foundCount := first.Field("count")
	if !foundID || id.String() != "1" || !foundCount || count.String() != "1" {
		t.Fatalf("first group fields: id=%v found=%t count=%v found=%t", id, foundID, count, foundCount)
	}
	if aggregationCalls != 1 {
		t.Fatalf("retry replayed completed aggregation: calls=%d, want 1", aggregationCalls)
	}

	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second group: ok=%t err=%v", ok, err)
	}
	id, foundID = second.Field("id")
	if !foundID || id.String() != "2" {
		t.Fatalf("second group id=%v found=%t, want 2", id, foundID)
	}
	if aggregationCalls != 2 {
		t.Fatalf("aggregation calls after second group=%d, want 2", aggregationCalls)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF: ok=%t err=%v, want clean EOF", ok, err)
	}
}

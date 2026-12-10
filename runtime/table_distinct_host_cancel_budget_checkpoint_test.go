package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-1903 exercises the Distinct fallback-comparer commit boundary across
// host cancellation, a failed retained-budget transfer, and a fresh retry.
func TestDistinctComparerCheckpointSurvivesHostCancelAndBudgetHandoff(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "id", Value: ListValue(NumberFromInt64(1), NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "id", Value: ListValue(NumberFromInt64(8), NumberFromInt64(9))}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: append([]Value(nil), rows...)}, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "P101903CancelAfterFallbackComparison",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			equal := args[0].String() == args[1].String()
			if comparerCalls == 1 {
				cancel()
			}
			return LogicalValue(equal), nil
		},
	})
	distinct, err := source.DistinctLazyWithComparer(comparer)
	if err != nil {
		t.Fatalf("DistinctLazyWithComparer: %v", err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatalf("Iterate: %v", err)
	}

	firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	first, ok, err := iterator.Next(firstContext)
	if err != nil || !ok {
		t.Fatalf("first Next=(%t,%v), want first unique row", ok, err)
	}
	firstID, found := first.Field("id")
	if !found || firstID.Kind() != KindList {
		t.Fatalf("first id=%v found=%t, want list key", firstID, found)
	}
	firstCharge := firstContext.BytesConsumed()
	if firstCharge == 0 {
		t.Fatal("first context retained no distinct index budget")
	}

	cancelContext := NewEvaluationContextWithLimits(host, 100, 1<<20)
	if _, ok, err := iterator.Next(cancelContext); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled comparer Next=(%t,%v), want context.Canceled", ok, err)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls at cancellation=%d, want 1", comparerCalls)
	}
	cancelCharge := cancelContext.BytesConsumed()
	if cancelCharge == 0 {
		t.Fatal("canceled context should own the retained fallback index")
	}
	if firstContext.BytesConsumed() != 0 {
		t.Fatalf("old context retained %d bytes after successful handoff, want 0", firstContext.BytesConsumed())
	}

	tooSmall := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, err := iterator.Next(tooSmall); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer=(%t,%v), want byte-budget failure", ok, err)
	}
	if cancelContext.BytesConsumed() != cancelCharge || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("failed transfer changed ownership: canceled=%d undersized=%d, want %d/0",
			cancelContext.BytesConsumed(), tooSmall.BytesConsumed(), cancelCharge)
	}
	if comparerCalls != 1 {
		t.Fatalf("budget failure replayed comparer: calls=%d, want 1", comparerCalls)
	}

	retryContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	last, ok, err := iterator.Next(retryContext)
	if err != nil || !ok {
		t.Fatalf("fresh-context retry=(%t,%v), want next unique row", ok, err)
	}
	lastID, found := last.Field("id")
	if !found || lastID.Kind() != KindList || lastID.String() != ListValue(NumberFromInt64(8), NumberFromInt64(9)).String() {
		t.Fatalf("retry id=%v found=%t, want [8,9]", lastID, found)
	}
	// One call decided the canceled duplicate; one later call compared the
	// final unique key. The completed duplicate decision must not be replayed.
	if comparerCalls != 2 {
		t.Fatalf("comparer calls after retry=%d, want 2 total", comparerCalls)
	}
	if _, ok, err := iterator.Next(retryContext); ok || err != nil {
		t.Fatalf("EOF=(%t,%v), want clean EOF", ok, err)
	}
	if firstContext.BytesConsumed() != 0 || cancelContext.BytesConsumed() != 0 ||
		tooSmall.BytesConsumed() != 0 || retryContext.BytesConsumed() != 0 {
		t.Fatalf("retained budget leaked: first=%d canceled=%d undersized=%d retry=%d, want all zero",
			firstContext.BytesConsumed(), cancelContext.BytesConsumed(), tooSmall.BytesConsumed(), retryContext.BytesConsumed())
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
}

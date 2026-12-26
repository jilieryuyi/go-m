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
	public := &validatingTableIterator{inner: iterator, columns: []TableColumn{{Name: "key"}, {Name: "total"}}, normalizeRows: true}
	defer public.Close()

	limited := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	if err := limited.consumeRows(1); err != nil {
		t.Fatalf("exhaust output row budget: %v", err)
	}
	if _, ok, err := public.Next(limited); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next=(ok=%t, err=%v), want output row budget failure", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after output admission failure=%d, want 1", callbackCalls)
	}
	if !public.hasPendingRow || !public.pendingRowNormalized || public.pendingRow.Kind() != KindRecord {
		t.Fatalf("completed output checkpoint: pending=%t normalized=%t kind=%v, want a retained normalized row", public.hasPendingRow, public.pendingRowNormalized, public.pendingRow.Kind())
	}

	retryContext := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	row, ok, err := public.Next(retryContext)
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
	if public.hasPendingRow || iterator.active {
		t.Fatalf("published group checkpoint remains retained: pending=%t active=%t", public.hasPendingRow, iterator.active)
	}
}


func TestLocalGroupOutputRetryKeepsCheckpointWhenNewContextCannotAdmitRetainedState(t *testing.T) {
	callbackCalls := 0
	iterator := &localGroupStreamingIterator{
		inner: &sliceTableIterator{rows: []Value{
			mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
		}},
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
		aggregations: []TableAggregation{{
			Name: "total",
			Function: FunctionValue(&NativeFunction{
				Name: "P10998Aggregate",
				Parameters: []NativeParameter{{Name: "group"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					callbackCalls++
					return NumberFromInt64(88), nil
				},
			}),
		}},
	}
	public := &validatingTableIterator{inner: iterator, columns: []TableColumn{{Name: "key"}, {Name: "total"}}, normalizeRows: true}
	defer public.Close()

	original := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	if err := original.consumeRows(1); err != nil {
		t.Fatalf("exhaust original output row budget: %v", err)
	}
	if _, ok, err := public.Next(original); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("initial Next=(ok=%t, err=%v), want output row limit", ok, err)
	}
	originalCharge := original.BytesConsumed()
	if originalCharge == 0 {
		t.Fatal("initial context has no retained-state reservation")
	}

	undersized := NewEvaluationContextWithLimits(nil, 1, 1)
	if _, ok, err := public.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(ok=%t, err=%v), want retained-state byte limit", ok, err)
	}
	if got := original.BytesConsumed(); got != originalCharge {
		t.Fatalf("failed transfer changed original context charge to %d, want %d", got, originalCharge)
	}
	if callbackCalls != 1 || !public.hasPendingRow || !public.pendingRowNormalized {
		t.Fatalf("after rejected transfer callback calls=%d pending=%t normalized=%t, want 1/true/true", callbackCalls, public.hasPendingRow, public.pendingRowNormalized)
	}

	retry := NewEvaluationContext()
	row, ok, err := public.Next(retry)
	if err != nil || !ok {
		t.Fatalf("final retry=(ok=%t, err=%v), want completed row", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls=%d, want exactly 1", callbackCalls)
	}
	if got := original.BytesConsumed(); got != 0 {
		t.Fatalf("original context retained %d bytes after successful transfer, want 0", got)
	}
	if value, found := row.Field("total"); !found || value.String() != "88" {
		t.Fatalf("total=%v found=%t, want 88", value, found)
	}
}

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
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{input})
	if err != nil {
		t.Fatalf("create input table: %v", err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{aggregation})
	if err != nil {
		t.Fatalf("create local streaming group: %v", err)
	}
	groupIterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("open grouped iterator: %v", err)
	}
	validating, ok := groupIterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("group iterator = %T, want validatingTableIterator", groupIterator)
	}
	if _, ok := validating.inner.(*localGroupStreamingIterator); !ok {
		t.Fatalf("group iterator inner = %T, want localGroupStreamingIterator", validating.inner)
	}
	defer groupIterator.Close()

	limited := NewEvaluationContextWithLimits(nil, 2, 1<<20)
	// Leave room for the source iterator to read its input row. The second
	// row admission is the public Group output boundary and must fail only
	// after the aggregation result has been checkpointed.
	if err := limited.consumeRows(1); err != nil {
		t.Fatalf("exhaust output row budget: %v", err)
	}
	if _, ok, err := groupIterator.Next(limited); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("limited Next=(ok=%t, err=%v), want output row budget failure", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls after output admission failure=%d, want 1", callbackCalls)
	}
	if !validating.hasPendingRow || !validating.pendingRowNormalized || validating.pendingRow.Kind() != KindRecord {
		t.Fatalf("completed output checkpoint: pending=%t normalized=%t kind=%v, want a retained normalized row", validating.hasPendingRow, validating.pendingRowNormalized, validating.pendingRow.Kind())
	}

	retryContext := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	row, ok, err := groupIterator.Next(retryContext)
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
	if validating.hasPendingRow || validating.inner.(*localGroupStreamingIterator).active {
		t.Fatalf("published group checkpoint remains retained: pending=%t active=%t", validating.hasPendingRow, validating.inner.(*localGroupStreamingIterator).active)
	}
}


func TestLocalGroupOutputRetryKeepsCheckpointWhenNewContextCannotAdmitRetainedState(t *testing.T) {
	callbackCalls := 0
	source, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("B")}),
	})
	if err != nil {
		t.Fatalf("create input table: %v", err)
	}
	grouped, err := source.GroupLocalStreaming([]string{"key"}, []TableAggregation{{
		Name: "total",
		Function: FunctionValue(&NativeFunction{
			Name: "P10998Aggregate",
			Parameters: []NativeParameter{{Name: "group"}},
			Contextual: func([]Value, *EvaluationContext) (Value, error) {
				callbackCalls++
				return NumberFromInt64(88), nil
			},
		}),
	}})
	if err != nil {
		t.Fatalf("create local streaming group: %v", err)
	}
	groupIterator, err := grouped.Iterate()
	if err != nil {
		t.Fatalf("open grouped iterator: %v", err)
	}
	validating, ok := groupIterator.(*validatingTableIterator)
	if !ok {
		t.Fatalf("group iterator = %T, want validatingTableIterator", groupIterator)
	}
	if _, valid := validating.inner.(*localGroupStreamingIterator); !valid {
		t.Fatalf("group iterator inner = %T, want localGroupStreamingIterator", validating.inner)
	}
	defer groupIterator.Close()

	original := NewEvaluationContextWithLimits(nil, 2, 1<<20)
	// The source row consumes the remaining row slot; the public output row
	// then fails admission after aggregation has completed.
	if err := original.consumeRows(1); err != nil {
		t.Fatalf("exhaust original output row budget: %v", err)
	}
	if _, ok, err := groupIterator.Next(original); ok || !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("initial Next=(ok=%t, err=%v), want output row limit", ok, err)
	}
	originalCharge := original.BytesConsumed()
	if originalCharge == 0 {
		t.Fatal("initial context has no retained-state reservation")
	}
	// The public Group iterator's schema index is a reusable cache owned by
	// the context that built it. Local Group deliberately excludes this root
	// cache from retained-checkpoint handoff; only the pending normalized row
	// and Group subtree reservations move to the retry context.
	if validating.indexReservation == nil || validating.indexReservation.Context() != original {
		t.Fatalf("schema index reservation=%#v; want cache owned by original context", validating.indexReservation)
	}
	schemaCacheCharge := validating.indexReservation.Bytes()
	if schemaCacheCharge == 0 || schemaCacheCharge > originalCharge {
		t.Fatalf("schema cache charge=%d, original total=%d", schemaCacheCharge, originalCharge)
	}

	undersized := NewEvaluationContextWithLimits(nil, 1, 1)
	if _, ok, err := groupIterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized retry=(ok=%t, err=%v), want retained-state byte limit", ok, err)
	}
	if got := original.BytesConsumed(); got != originalCharge {
		t.Fatalf("failed transfer changed original context charge to %d, want %d", got, originalCharge)
	}
	if callbackCalls != 1 || !validating.hasPendingRow || !validating.pendingRowNormalized {
		t.Fatalf("after rejected transfer callback calls=%d pending=%t normalized=%t, want 1/true/true", callbackCalls, validating.hasPendingRow, validating.pendingRowNormalized)
	}

	retry := NewEvaluationContext()
	row, ok, err := groupIterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("final retry=(ok=%t, err=%v), want completed row", ok, err)
	}
	if callbackCalls != 1 {
		t.Fatalf("aggregation callback calls=%d, want exactly 1", callbackCalls)
	}
	if got := original.BytesConsumed(); got != schemaCacheCharge {
		t.Fatalf("original context retained %d bytes after successful transfer, want only its %d-byte reusable schema cache", got, schemaCacheCharge)
	}
	if validating.indexReservation == nil || validating.indexReservation.Context() != original ||
		validating.indexReservation.Bytes() != schemaCacheCharge {
		t.Fatalf("schema cache ownership changed after row handoff: reservation=%#v bytes=%d", validating.indexReservation, schemaCacheCharge)
	}
	if value, found := row.Field("total"); !found || value.String() != "88" {
		t.Fatalf("total=%v found=%t, want 88", value, found)
	}
}

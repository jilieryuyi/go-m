package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

// P7-189: composite values use the semantic-equality fallback rather than
// the scalar hash index. A failed retained-state charge must leave the
// current source row pending so a caller can retry with a larger budget.
func TestDistinctCompositeFallbackRetriesBudgetWithoutDoubleCounting(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{
			Name:  "key",
			Value: ListValue(NumberFromInt64(1), NumberFromInt64(2)),
		}),
	}
	consumed := 0
	source := &countingDistinctIterator{rows: rows, consumed: &consumed}
	stats := newTableExecutionStats()
	iterator := &distinctTableIterator{
		inner:    source,
		keyNames: []string{"key"},
		seen:     make(map[string]struct{}),
		stats:    stats,
	}

	// 64 bytes initializes the distinct index; one fallback Value-slot
	// reservation must fail because the budget is one byte too small.
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 64+distinctFallbackEntryBytes-1)); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next: ok=%t err=%v, want fallback retention budget failure", ok, err)
	}
	if consumed != 1 {
		t.Fatalf("source consumed=%d after failed retention, want exactly 1", consumed)
	}
	if iterator.index != 0 || len(iterator.fallback) != 0 {
		t.Fatalf("failed retention mutated distinct state: index=%d fallback=%d", iterator.index, len(iterator.fallback))
	}

	row, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 4096))
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want retained composite row", ok, err)
	}
	key, found := row.Field("key")
	if !found || key.Kind() != KindList {
		t.Fatalf("retried row key=%v found=%t, want list key", key, found)
	}
	if consumed != 1 {
		t.Fatalf("source consumed=%d after retry, want exactly 1", consumed)
	}
	if iterator.index != 1 || len(iterator.fallback) != 1 {
		t.Fatalf("successful retry state: index=%d fallback=%d, want 1 and 1", iterator.index, len(iterator.fallback))
	}
	got := stats.Snapshot().Operators["Distinct"]
	if got.RowsIn != 1 || got.RowsOut != 1 || got.DistinctFallbackBytes != uint64(distinctFallbackEntryBytes) {
		t.Fatalf("distinct stats after retry=%#v, want one row and one conservative Value-slot fallback charge", got)
	}
}


func TestDistinctFallbackChargesEveryRetainedValueSlot(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
	}
	consumed := 0
	source := &countingDistinctIterator{rows: rows, consumed: &consumed}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"key"}, seen: make(map[string]struct{})}
	// Each retained fallback slot costs distinctFallbackEntryBytes, but the second
	// row additionally needs a valueEqualityPairRetainedBytes comparison frame, so
	// the budget must cover both the doubled slots and one frame.
	context := NewEvaluationContextWithLimits(nil, 200, 64+2*distinctFallbackEntryBytes+int64(valueEqualityPairRetainedBytes))
	for index := range rows {
		if _, ok, err := iterator.Next(context); err != nil || !ok {
			t.Fatalf("Next row %d: ok=%t err=%v", index, ok, err)
		}
		want := int64(64) + int64(index+1)*distinctFallbackEntryBytes
		if got := context.BytesConsumed(); got != want {
			t.Fatalf("bytes after row %d = %d, want %d", index, got, want)
		}
	}
	if len(iterator.fallback) != 2 {
		t.Fatalf("fallback entries=%d, want 2", len(iterator.fallback))
	}
}


func TestDistinctFallbackCapacityBudgetIsAtomic(t *testing.T) {
	// The third key is deliberately wider than the retained ones so the equality
	// scan short-circuits on length mismatch with a single retained frame. That
	// leaves the fallback growth reservation as the charge that fails, which is
	// the atomicity property under test.
	rows := []Value{
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(1))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(2))}),
		mustRecord(t, RecordField{Name: "key", Value: ListValue(NumberFromInt64(3), NumberFromInt64(4))}),
	}
	consumed := 0
	source := &countingDistinctIterator{rows: rows, consumed: &consumed}
	iterator := &distinctTableIterator{inner: source, keyNames: []string{"key"}, seen: make(map[string]struct{})}
	slotBytes := int64(unsafe.Sizeof(Value{}))
	_, growthSlack := tableSliceGrowthSlack(2, 3, slotBytes)
	baseBytes := int64(64)
	ctx := NewEvaluationContextWithLimits(nil, 200, baseBytes+2*distinctFallbackEntryBytes+distinctFallbackEntryBytes+growthSlack-1)
	for i := 0; i < 2; i++ {
		if _, ok, err := iterator.Next(ctx); err != nil || !ok {
			t.Fatalf("Next row %d: ok=%t err=%v", i, ok, err)
		}
	}
	before := ctx.BytesConsumed()
	if _, _, err := iterator.Next(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("third Next error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != before {
		t.Fatalf("failed growth reservation consumed %d bytes; want unchanged %d", got, before)
	}
	if len(iterator.fallback) != 2 {
		t.Fatalf("fallback entries after failed growth = %d, want 2", len(iterator.fallback))
	}
}

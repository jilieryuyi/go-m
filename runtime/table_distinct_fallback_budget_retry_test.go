package runtime

import (
	"errors"
	"testing"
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

	// 64 bytes initializes the distinct index; the additional 72-byte
	// fallback retention charge must fail under this budget.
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

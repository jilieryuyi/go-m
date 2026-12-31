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

// P10-983 checks that an explicit Close refunds fallback-index reservations
// to the most recent EvaluationContext owner after a failed growth attempt.
func TestDistinctFallbackGrowthFailureCloseRefundsLatestContext(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, Value, Value) TableRowIterator
		distinct func(TableRowIterator) *distinctTableIterator
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, _, comparer Value) TableRowIterator {
				return &distinctTableIterator{inner: source, comparer: comparer, seen: make(map[string]struct{})}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return it.(*distinctTableIterator) },
		},
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterProjectDistinctTableIterator).distinct },
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterThenProjectDistinctTableIterator).distinct },
		},
	}

	// Index bytes retained once two rows have been accepted: the hash-index
	// base plus two fallback entries at their actual capacities.
	capacity := 0
	indexBudget := tableHashIndexBaseBytes
	for count := 1; count <= 2; count++ {
		nextCapacity, slack := tableSliceGrowthSlack(capacity, count, int64(unsafe.Sizeof(Value{})))
		indexBudget += distinctFallbackEntryBytes + slack
		capacity = nextCapacity
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
				retryTestRowWithKeep(3, true),
			}}
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				return LogicalValue(true), nil
			})
			comparer := retryTestComparer("always-distinct", func([]Value) (Value, error) {
				return LogicalValue(false), nil
			})
			iterator := builder.build(source, predicate, comparer)
			distinct := builder.distinct(iterator)

			// The plain Distinct builder never evaluates the RowFilter; each fused
			// builder evaluates it once per source row. Row N scans the N-1 entries
			// already retained, so three rows cost three comparer tuples in total.
			predicatesPerRow := 0
			if builder.name != "ordinary-distinct" {
				predicatesPerRow = 1
			}
			// The third row scans the two entries retained by the first two rows, so
			// three rows cost three comparer tuples in total.
			// The third row completes its duplicate scan and then fails while
			// reserving fallback growth, so size the budget to admit every charge
			// up to that reservation but not the reservation itself.
			_, slackBytes := tableSliceGrowthSlack(capacity, 3, int64(unsafe.Sizeof(Value{})))
			growthBytes := distinctFallbackEntryBytes + slackBytes
			// Filter predicate argument tuples are refunded after each committed
			// decision; only the three comparer invocations remain cumulative.
			preGrowth := indexBudget + distinctCallbackBytes(0, 3)
			original := NewEvaluationContextWithLimits(nil, 100, preGrowth+growthBytes-1)
			for wantID := 1; wantID <= 2; wantID++ {
				_, ok, err := iterator.Next(original)
				if err != nil || !ok {
					t.Fatalf("Next row %d: ok=%t err=%v", wantID, ok, err)
				}
			}
			retained := distinct.resourceReservation.Bytes()
			if retained <= tableHashIndexBaseBytes {
				t.Fatalf("retained bytes=%d, want initialized fallback index", retained)
			}
			if _, ok, err := iterator.Next(original); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("growth attempt: ok=%t err=%v, want byte-limit error", ok, err)
			}
			// Comparer callback tuples stay charged after invocation. Filter predicate
			// tuples have already been refunded, so failed growth leaves only the
			// retained index plus comparer charges.
			if original.BytesConsumed() != preGrowth {
				t.Fatalf("original charge after failed growth=%d, want %d", original.BytesConsumed(), preGrowth)
			}

			// The third row stays pending, so the handoff call resumes at the
			// growth reservation without re-running the predicate or the scan.
			handoff := NewEvaluationContextWithLimits(nil, 100, retained+growthBytes-1)
			if _, ok, err := iterator.Next(handoff); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("handoff growth attempt: ok=%t err=%v, want byte-limit error", ok, err)
			}
			// Only the retained index moves to the new owner; the original context
			// keeps exactly the permanent callback tuples it accumulated.
			callbackBytes := distinctCallbackBytes(0, 3)
			if original.BytesConsumed() != callbackBytes || handoff.BytesConsumed() != retained {
				t.Fatalf("charges before Close: original=%d handoff=%d, want %d/%d",
					original.BytesConsumed(), handoff.BytesConsumed(), callbackBytes, retained)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("repeated Close: %v", err)
			}
			if handoff.BytesConsumed() != 0 || original.BytesConsumed() != callbackBytes {
				t.Fatalf("charges after Close: original=%d handoff=%d, want %d/0",
					original.BytesConsumed(), handoff.BytesConsumed(), preGrowth)
			}
			if distinct.resourceReservation != nil || len(distinct.fallback) != 0 || distinct.hasPendingRow ||
				distinct.hasPendingCompositeKey || distinct.pendingEquality != nil {
				t.Fatalf("Distinct retained state survived Close: reservation=%v fallback=%d pendingRow=%t composite=%t equality=%v",
					distinct.resourceReservation, len(distinct.fallback), distinct.hasPendingRow,
					distinct.hasPendingCompositeKey, distinct.pendingEquality)
			}
		})
	}
}

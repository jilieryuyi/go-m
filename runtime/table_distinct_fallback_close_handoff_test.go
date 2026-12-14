package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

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
			preGrowth := indexBudget + distinctCallbackBytes(3*predicatesPerRow, 3)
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
			// Callback tuples stay charged after each callback returns, so the
			// failed growth leaves the index reservation plus those tuples but no
			// refund of the rejected growth request.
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
			callbackBytes := distinctCallbackBytes(3*predicatesPerRow, 3)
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

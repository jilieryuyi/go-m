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

	capacity := 0
	totalBudget := tableHashIndexBaseBytes
	for count := 1; count <= 3; count++ {
		nextCapacity, slack := tableSliceGrowthSlack(capacity, count, int64(unsafe.Sizeof(Value{})))
		totalBudget += distinctFallbackEntryBytes + slack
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
			comparer := retryTestFunction("always-distinct", func([]Value) (Value, error) {
				return LogicalValue(false), nil
			})
			iterator := builder.build(source, predicate, comparer)
			distinct := builder.distinct(iterator)

			original := NewEvaluationContextWithLimits(nil, 100, totalBudget-1)
			for wantID := 1; wantID <= 2; wantID++ {
				row, ok, err := iterator.Next(original)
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
			if original.BytesConsumed() != retained {
				t.Fatalf("original charge after failed growth=%d, want %d", original.BytesConsumed(), retained)
			}

			// The next call transfers the retained balance before attempting
			// growth. Its exact-size budget admits transfer but rejects growth.
			handoff := NewEvaluationContextWithLimits(nil, 100, retained)
			if _, ok, err := iterator.Next(handoff); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("handoff growth attempt: ok=%t err=%v, want byte-limit error", ok, err)
			}
			if original.BytesConsumed() != 0 || handoff.BytesConsumed() != retained {
				t.Fatalf("charges before Close: original=%d handoff=%d, want 0/%d",
					original.BytesConsumed(), handoff.BytesConsumed(), retained)
			}

			if err := iterator.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if err := iterator.Close(); err != nil {
				t.Fatalf("repeated Close: %v", err)
			}
			if handoff.BytesConsumed() != 0 || original.BytesConsumed() != 0 {
				t.Fatalf("charges after Close: original=%d handoff=%d, want 0/0",
					original.BytesConsumed(), handoff.BytesConsumed())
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

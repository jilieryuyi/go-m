package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-981 combines a transient comparer failure with a failed retained-budget
// transfer. Neither interruption may consume the candidate or lose its
// completed Filter result; a later adequately budgeted context must resume it.
func TestFusedDistinctComparerRetrySurvivesBudgetTransferFailure(t *testing.T) {
	builders := []struct {
		name     string
		build    func(TableRowIterator, Value, Value) TableRowIterator
		reserved func(TableRowIterator) int64
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			reserved: func(it TableRowIterator) int64 {
				return it.(*filterProjectDistinctTableIterator).distinct.resourceReservation.Bytes()
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			reserved: func(it TableRowIterator) int64 {
				return it.(*filterThenProjectDistinctTableIterator).distinct.resourceReservation.Bytes()
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
				retryTestRowWithKeep(3, true),
			}}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := FunctionValue(&NativeFunction{
				Name:       "BudgetTransferRetryComparer",
				Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
				Implementation: func([]Value) (Value, error) {
					comparerCalls++
					if comparerCalls == 1 {
						return Value{}, context.Canceled
					}
					return LogicalValue(comparerCalls == 2), nil
				},
			})
			iterator := builder.build(source, predicate, comparer)
			defer iterator.Close()

			original := NewEvaluationContextWithLimits(nil, 100, 4096)
			first, ok, err := iterator.Next(original)
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first row", ok, err)
			}
			firstID, _ := first.Field("id")
			if firstID.String() != "1" {
				t.Fatalf("first output id=%s, want 1", firstID)
			}

			if _, ok, err := iterator.Next(original); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("transient comparer error: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("after comparer error: predicate=%d comparer=%d source=%d, want 2/1/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}
			retained := builder.reserved(iterator)
			if retained <= tableHashIndexBaseBytes {
				t.Fatalf("retained Distinct bytes=%d, want initialized index plus comparer fallback slot", retained)
			}

			undersized := NewEvaluationContextWithLimits(nil, 100, retained-1)
			if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("undersized transfer: ok=%t err=%v, want byte-limit error", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("after failed transfer: predicate=%d comparer=%d source=%d, want unchanged 2/1/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}
			originalBefore := original.BytesConsumed()
			if originalBefore <= retained {
				t.Fatalf("original context charge=%d, want distinct reservation %d plus retained callback tuples", originalBefore, retained)
			}
			// The two failed/retried comparer invocations retain their two-Value
			// argument tuples on the original context. Fused Filter predicate
			// tuples are scoped and have already been refunded.
			if originalBefore != retained+2*fusionBudgetCallbackSlotBytes() || undersized.BytesConsumed() != 0 {
				t.Fatalf("charges after failed transfer: original=%d undersized=%d, want %d/0",
					original.BytesConsumed(), undersized.BytesConsumed(), retained+2*fusionBudgetCallbackSlotBytes())
			}

			retry := NewEvaluationContextWithLimits(nil, 100, 4096)
			last, ok, err := iterator.Next(retry)
			if err != nil || !ok {
				t.Fatalf("healthy retry: ok=%t err=%v, want third unique row", ok, err)
			}
			lastID, _ := last.Field("id")
			if lastID.String() != "3" {
				t.Fatalf("retry output id=%s, want 3 (second row is duplicate)", lastID)
			}
			if predicateCalls != 3 || comparerCalls != 3 || source.nextCalls != 3 {
				t.Fatalf("final calls: predicate=%d comparer=%d source=%d, want 3/3/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
			if got := original.BytesConsumed(); got != originalBefore-retained {
				t.Fatalf("original context after successful transfer=%d, want retained comparer argument tuples %d", got, originalBefore-retained)
			}
			if undersized.BytesConsumed() != 0 {
				t.Fatalf("undersized budget owner charged after successful transfer: %d", undersized.BytesConsumed())
			}
		})
	}
}

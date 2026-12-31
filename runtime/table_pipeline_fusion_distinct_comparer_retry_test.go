package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-978 checks the hand-off from a completed Filter predicate to the
// Distinct comparer. A transient comparer failure must retain the projected
// candidate and must not replay the predicate when the same row is retried.
func TestFusedDistinctComparerTransientFailureRetainsFilteredCandidate(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, Value, Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{comparer: comparer, seen: make(map[string]struct{})},
				}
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
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			rows := []Value{
				retryTestRowWithKeep(1, true),
				retryTestRowWithKeep(2, true),
				retryTestRowWithKeep(3, true),
			}
			source := &scriptedFusionSource{rows: rows}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := FunctionValue(&NativeFunction{
				Name: "RetryingComparer",
				Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
				Implementation: func([]Value) (Value, error) {
					comparerCalls++
					if comparerCalls == 1 {
						return Value{}, context.Canceled
					}
					// Candidate 2 is treated as a duplicate; candidate 3 is unique.
					return LogicalValue(comparerCalls == 2), nil
				},
			})
			iterator := builder.build(source, predicate, comparer)
			defer iterator.Close()

			first, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("first Next = (ok=%t, err=%v), want first row", ok, err)
			}
			firstID, _ := first.Field("id")
			if firstID.String() != "1" {
				t.Fatalf("first output id=%s, want 1", firstID)
			}

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("second Next = (ok=%t, err=%v), want transient comparer cancellation", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("after comparer interruption: predicates=%d comparer=%d source=%d, want 2/1/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}

			last, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want next unique row", ok, err)
			}
			lastID, _ := last.Field("id")
			if lastID.String() != "3" {
				t.Fatalf("retry output id=%s, want 3 (candidate 2 is duplicate)", lastID)
			}
			if predicateCalls != 3 || comparerCalls != 3 || source.nextCalls != 3 {
				t.Fatalf("final calls: predicates=%d comparer=%d source=%d, want 3/3/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
		})
	}
}

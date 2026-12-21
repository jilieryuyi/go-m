package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-979 exercises the comparer-success / host-cancellation boundary in both
// fused Filter/Project/Distinct orders. The successful duplicate decision must
// be committed on retry without invoking user comparer code a second time.
func TestFusedDistinctComparerDecisionSurvivesHostCancellation(t *testing.T) {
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
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			comparer := FunctionValue(&NativeFunction{
				Name: "CancelAfterDuplicateDecision",
				Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
				Implementation: func([]Value) (Value, error) {
					comparerCalls++
					if comparerCalls == 1 {
						cancel()
						return LogicalValue(true), nil
					}
					return LogicalValue(false), nil
				},
			})
			iterator := builder.build(source, predicate, comparer)
			defer iterator.Close()

			first, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first unique row", ok, err)
			}
			firstID, _ := first.Field("id")
			if firstID.String() != "1" {
				t.Fatalf("first output id=%s, want 1", firstID)
			}

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted Next: ok=%t err=%v, want context.Canceled after comparer success", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("after interruption: predicates=%d comparer=%d source=%d, want 2/1/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}

			third, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("healthy retry: ok=%t err=%v, want next unique row", ok, err)
			}
			thirdID, _ := third.Field("id")
			if thirdID.String() != "3" {
				t.Fatalf("retry output id=%s, want 3 (row 2 was committed as duplicate)", thirdID)
			}
			if predicateCalls != 3 || comparerCalls != 2 || source.nextCalls != 3 {
				t.Fatalf("after retry: predicates=%d comparer=%d source=%d, want 3/2/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
		})
	}
}

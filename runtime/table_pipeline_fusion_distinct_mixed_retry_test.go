package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-980 composes two distinct retry boundaries on the same fused candidate:
// a transient comparer error, followed by a successful duplicate decision
// that cancels the host context before the decision is committed.
func TestFusedDistinctComparerAlternatesTransientErrorAndCancellation(t *testing.T) {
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
				Name: "AlternatingRetryComparer",
				Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
				Implementation: func([]Value) (Value, error) {
					comparerCalls++
					switch comparerCalls {
					case 1:
						return Value{}, context.Canceled
					case 2:
						cancel()
						return LogicalValue(true), nil
					default:
						return LogicalValue(false), nil
					}
				},
			})
			iterator := builder.build(source, predicate, comparer)
			defer iterator.Close()

			first, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first row", ok, err)
			}
			firstID, _ := first.Field("id")
			if firstID.String() != "1" {
				t.Fatalf("first output id=%s, want 1", firstID)
			}

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("transient comparer failure: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 1 || source.nextCalls != 2 {
				t.Fatalf("after transient failure: predicates=%d comparer=%d source=%d, want 2/1/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("comparer-success cancellation: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if predicateCalls != 2 || comparerCalls != 2 || source.nextCalls != 2 {
				t.Fatalf("after comparer cancellation: predicates=%d comparer=%d source=%d, want 2/2/2",
					predicateCalls, comparerCalls, source.nextCalls)
			}

			last, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("healthy retry: ok=%t err=%v, want third unique row", ok, err)
			}
			lastID, _ := last.Field("id")
			if lastID.String() != "3" {
				t.Fatalf("retry output id=%s, want 3 (second row is duplicate)", lastID)
			}
			if predicateCalls != 3 || comparerCalls != 3 || source.nextCalls != 3 {
				t.Fatalf("final calls: predicates=%d comparer=%d source=%d, want 3/3/3",
					predicateCalls, comparerCalls, source.nextCalls)
			}
		})
	}
}

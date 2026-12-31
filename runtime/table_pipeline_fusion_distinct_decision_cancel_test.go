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


// A successful Filter predicate commits before host cancellation is observed.
// Its temporary argument tuple must therefore be refunded in both fusion
// orders, and retry must resume after the predicate rather than invoke it again.
func TestFusedDistinctPredicateDecisionRefundsBudgetBeforeHostCancellation(t *testing.T) {
	builders := []struct {
		name      string
		build     func(TableRowIterator, Value) TableRowIterator
		reservations func(TableRowIterator) int
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
			reservations: func(iterator TableRowIterator) int {
				return len(iterator.(*filterProjectDistinctTableIterator).callbackArgumentReservations)
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
			reservations: func(iterator TableRowIterator) int {
				return len(iterator.(*filterThenProjectDistinctTableIterator).callbackArgumentReservations)
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			predicateCalls := 0
			predicate := retryTestFunction("cancel-after-second-predicate", func([]Value) (Value, error) {
				predicateCalls++
				if predicateCalls == 2 {
					cancel()
				}
				return LogicalValue(true), nil
			})
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(911, true),
				retryTestRowWithKeep(912, true),
			}}
			iterator := builder.build(source, predicate)
			defer iterator.Close()

			first, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first row", ok, err)
			}
			if id, _ := first.Field("id"); id.String() != "911" {
				t.Fatalf("first row id=%s, want 911", id)
			}

			canceled := NewEvaluationContextWithContext(host)
			if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next: ok=%t err=%v, want context.Canceled after predicate success", ok, err)
			}
			if got := builder.reservations(iterator); got != 0 {
				t.Fatalf("pending predicate callback reservations=%d, want 0 after committed decision refund", got)
			}
			if predicateCalls != 2 || source.nextCalls != 2 {
				t.Fatalf("after cancellation: predicates=%d source Next=%d, want 2/2", predicateCalls, source.nextCalls)
			}

			retry, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next: ok=%t err=%v, want second row", ok, err)
			}
			if id, _ := retry.Field("id"); id.String() != "912" {
				t.Fatalf("retry row id=%s, want 912", id)
			}
			if predicateCalls != 2 || source.nextCalls != 2 {
				t.Fatalf("retry replayed committed predicate/source: predicates=%d source Next=%d, want 2/2", predicateCalls, source.nextCalls)
			}
		})
	}
}

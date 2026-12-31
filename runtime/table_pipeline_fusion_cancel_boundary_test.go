package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestFusedDistinctStopsBeforeNextPredicateAfterCancellation(t *testing.T) {
	for _, order := range []string{"project-filter-distinct", "filter-project-distinct"} {
		t.Run(order, func(t *testing.T) {
			row := retryTestRowWithKeep(91, true)
			base, cancel := context.WithCancel(context.Background())
			firstCalls, secondCalls := 0, 0
			first := retryTestFunction("cancel-first-predicate", func([]Value) (Value, error) {
				firstCalls++
				cancel()
				return LogicalValue(true), nil
			})
			second := retryTestFunction("second-predicate", func([]Value) (Value, error) {
				secondCalls++
				return LogicalValue(true), nil
			})

			var iterator TableRowIterator
			if order == "project-filter-distinct" {
				iterator = &filterProjectDistinctTableIterator{
					inner: &sliceTableIterator{rows: []Value{row}},
					names: []string{"id", "keep"},
					predicates: []Value{first, second},
					indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			} else {
				iterator = &filterThenProjectDistinctTableIterator{
					inner: &sliceTableIterator{rows: []Value{row}},
					predicates: []Value{first, second},
					indexes: []int{0, 0},
					names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			}
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(base, 10, 4096)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
			}
			if firstCalls != 1 || secondCalls != 0 {
				t.Fatalf("predicate calls after cancellation: first=%d second=%d, want 1 and 0", firstCalls, secondCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "91" {
				t.Fatalf("retry row id=%v found=%t, want 91", id, found)
			}
			if firstCalls != 1 || secondCalls != 1 {
				t.Fatalf("predicate calls after retry: first=%d second=%d, want exactly 1 each", firstCalls, secondCalls)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("EOF = (ok=%t, err=%v), want EOF", ok, err)
			}
		})
	}
}

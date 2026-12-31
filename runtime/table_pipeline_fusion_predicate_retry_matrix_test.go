package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestFusedPredicateStageRetryDoesNotReevaluateCompletedPredicates(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, []Value, []int) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator, predicates []Value, indexes []int) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner,
					names: []string{"id", "keep"},
					predicates: predicates,
					indexes: indexes,
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator, predicates []Value, indexes []int) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner,
					predicates: predicates,
					indexes: indexes,
					names: []string{"id"},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			row := retryTestRowWithKeep(87, true)
			source := &scriptedFusionSource{rows: []Value{row}}
			firstCalls, secondCalls := 0, 0
			first := retryTestFunction("first-stage-stable", func(args []Value) (Value, error) {
				firstCalls++
				keep, found := args[0].Field("keep")
				if !found { return Value{}, ErrTypeMismatch }
				return keep, nil
			})
			second := retryTestFunction("second-stage-transient", func([]Value) (Value, error) {
				secondCalls++
				if secondCalls == 1 { return Value{}, context.Canceled }
				return LogicalValue(true), nil
			})
			indexes := []int{0, 0}
			iterator := builder.build(source, []Value{first, second}, indexes)
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want transient second-predicate cancellation", ok, err)
			}
			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want retained row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "87" {
				t.Fatalf("retry output id=%v found=%t, want 87", id, found)
			}
			if firstCalls != 1 || secondCalls != 2 {
				t.Fatalf("predicate calls first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
			}
			if indexes[0] != 1 || indexes[1] != 1 {
				t.Fatalf("stage-local row indexes=%v, want [1 1]", indexes)
			}
			if source.nextCalls != 1 {
				t.Fatalf("source Next calls=%d, want exactly 1", source.nextCalls)
			}
		})
	}
}

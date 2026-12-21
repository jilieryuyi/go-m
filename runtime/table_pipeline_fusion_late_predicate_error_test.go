package runtime

import (
	"errors"
	"strings"
	"testing"
)

func TestFusedDistinctIteratorsCacheLaterPredicateAndCloseErrors(t *testing.T) {
	predicateFailure := errors.New("second predicate failed permanently")
	closeFailure := errors.New("source close failed")
	row := retryTestRowWithKeep(87, true)

	builders := []struct {
		name string
		build func(TableRowIterator, []Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicates []Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id", "keep"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicates []Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			firstCalls, secondCalls := 0, 0
			first := retryTestFunction("first-predicate", func([]Value) (Value, error) {
				firstCalls++
				return LogicalValue(true), nil
			})
			second := retryTestFunction("second-predicate", func([]Value) (Value, error) {
				secondCalls++
				return Value{}, predicateFailure
			})
			source := &scriptedFusionSource{rows: []Value{row}, closeErr: closeFailure}
			iterator := builder.build(source, []Value{first, second})

			for attempt := 1; attempt <= 2; attempt++ {
				_, ok, err := iterator.Next(NewEvaluationContext())
				if ok || !errors.Is(err, predicateFailure) || !errors.Is(err, closeFailure) {
					t.Fatalf("Next attempt %d = (ok=%t, err=%v), want predicate and close errors", attempt, ok, err)
				}
				if !strings.Contains(err.Error(), "Table.SelectRows row 0") {
					t.Fatalf("error %q does not retain second predicate row context", err)
				}
			}
			if firstCalls != 1 || secondCalls != 1 {
				t.Fatalf("predicate calls first=%d second=%d, want exactly once each", firstCalls, secondCalls)
			}
			if source.nextCalls != 1 || source.closeCalls != 1 {
				t.Fatalf("source calls Next=%d Close=%d, want exactly once each", source.nextCalls, source.closeCalls)
			}
		})
	}
}

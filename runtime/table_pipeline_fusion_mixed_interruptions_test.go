package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-977 interleaves a transient predicate error with a successful predicate
// that cancels its consumer context. The pipeline must retain both the source
// row and the completed-stage cursor across both kinds of interruption.
func TestFusedDistinctPipelineResumesAcrossTransientErrorAndCancellation(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, []Value) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicates []Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id", "keep"},
					predicates: predicates, indexes: []int{0, 0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicates []Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"},
					predicates: predicates, indexes: []int{0, 0, 0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()

			calls := []int{0, 0, 0}
			first := retryTestFunction("stage-one", func([]Value) (Value, error) {
				calls[0]++
				return LogicalValue(true), nil
			})
			second := retryTestFunction("stage-two-transient-then-cancel", func([]Value) (Value, error) {
				calls[1]++
				if calls[1] == 1 {
					return Value{}, context.Canceled
				}
				cancel()
				return LogicalValue(true), nil
			})
			third := retryTestFunction("stage-three", func([]Value) (Value, error) {
				calls[2]++
				return LogicalValue(true), nil
			})
			source := &scriptedFusionSource{rows: []Value{retryTestRowWithKeep(977, true)}}
			iterator := builder.build(source, []Value{first, second, third})
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("first Next = (ok=%t, err=%v), want transient predicate cancellation", ok, err)
			}
			if calls[0] != 1 || calls[1] != 1 || calls[2] != 0 {
				t.Fatalf("after transient error calls=%v, want [1 1 0]", calls)
			}

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("second Next = (ok=%t, err=%v), want host-context cancellation", ok, err)
			}
			if calls[0] != 1 || calls[1] != 2 || calls[2] != 0 {
				t.Fatalf("after host cancellation calls=%v, want [1 2 0]", calls)
			}
			if source.nextCalls != 1 {
				t.Fatalf("source Next calls=%d, want exactly 1", source.nextCalls)
			}

			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("final retry = (ok=%t, err=%v), want retained row", ok, err)
			}
			id, found := row.Field("id")
			if !found || id.String() != "977" {
				t.Fatalf("output id=%v found=%t, want 977", id, found)
			}
			if calls[0] != 1 || calls[1] != 2 || calls[2] != 1 {
				t.Fatalf("final predicate calls=%v, want [1 2 1]", calls)
			}
			if source.nextCalls != 1 {
				t.Fatalf("source Next calls=%d, want exactly 1", source.nextCalls)
			}
			if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
				t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err)
			}
		})
	}
}

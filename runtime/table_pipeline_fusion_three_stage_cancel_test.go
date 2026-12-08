package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-976 exercises a three-stage pipeline where each completed predicate
// cancels a different consumer context. Every retry must resume at the next
// stage without replaying prior callbacks or reacquiring the source row.
func TestFusedThreePredicatePipelineResumesAcrossRepeatedCancellation(t *testing.T) {
	builders := []struct {
		name  string
		build func(TableRowIterator, []Value) TableRowIterator
	}{
		{
			name: "fused",
			build: func(inner TableRowIterator, predicates []Value) TableRowIterator {
				return &fusedFilterTableIterator{
					inner:      inner,
					predicates: predicates,
					indexes:    []int{0, 0, 0},
				}
			},
		},
		{
			name: "nested-unfused",
			build: func(inner TableRowIterator, predicates []Value) TableRowIterator {
				first := &filterTableIterator{inner: inner, predicate: predicates[0]}
				second := &filterTableIterator{inner: first, predicate: predicates[1]}
				return &filterTableIterator{inner: second, predicate: predicates[2]}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			row := retryTestRowWithKeep(976, true)
			source := &scriptedFusionSource{rows: []Value{row}}
			contexts := make([]context.Context, 3)
			cancels := make([]context.CancelFunc, 3)
			for i := range contexts {
				contexts[i], cancels[i] = context.WithCancel(context.Background())
				defer cancels[i]()
			}
			calls := []int{0, 0, 0}
			predicates := make([]Value, 3)
			for stage := range predicates {
				stage := stage
				predicates[stage] = retryTestFunction("three-stage-cancel", func([]Value) (Value, error) {
					calls[stage]++
					if calls[stage] == 1 {
						cancels[stage]()
					}
					return LogicalValue(true), nil
				})
			}

			iterator := builder.build(source, predicates)
			defer iterator.Close()

			for stage := 0; stage < 2; stage++ {
				_, ok, err := iterator.Next(NewEvaluationContextWithContext(contexts[stage]))
				if ok || !errors.Is(err, context.Canceled) {
					t.Fatalf("stage %d Next = (ok=%t, err=%v), want context cancellation", stage, ok, err)
				}
				for completed := 0; completed <= stage; completed++ {
					if calls[completed] != 1 {
						t.Fatalf("after cancellation %d, predicate %d calls=%d, want 1", stage, completed, calls[completed])
					}
				}
				if stage < 2 && calls[stage+1] != 0 {
					t.Fatalf("predicate %d ran before retry, calls=%d", stage+1, calls[stage+1])
				}
				if source.nextCalls != 1 {
					t.Fatalf("source Next calls after cancellation %d=%d, want 1", stage, source.nextCalls)
				}
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("final retry Next = (ok=%t, err=%v), want retained row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "976" {
				t.Fatalf("final row id=%v found=%t, want 976", id, found)
			}
			for stage, count := range calls {
				if count != 1 {
					t.Fatalf("predicate %d calls=%d, want exactly 1", stage, count)
				}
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

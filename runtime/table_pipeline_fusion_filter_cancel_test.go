package runtime

import (
	"context"
	"errors"
	"testing"
)

// A successful rejecting predicate commits its decision even when it cancels
// the consumer context. A retry must advance to the next source row rather
// than replaying the rejected row or its callback.
func TestFusedFilterCommitsRejectedPredicateBeforeCancellation(t *testing.T) {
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
					indexes:    []int{0, 0},
				}
			},
		},
		{
			name: "nested-unfused",
			build: func(inner TableRowIterator, predicates []Value) TableRowIterator {
				return &filterTableIterator{
					inner: &filterTableIterator{
						inner:     inner,
						predicate: predicates[0],
					},
					predicate: predicates[1],
				}
			},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()

			firstCalls, secondCalls := 0, 0
			first := retryTestFunction("reject-and-cancel", func(args []Value) (Value, error) {
				firstCalls++
				keep, ok := args[0].Field("keep")
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				if firstCalls == 1 {
					cancel()
				}
				return keep, nil
			})
			second := retryTestFunction("later-predicate", func([]Value) (Value, error) {
				secondCalls++
				return LogicalValue(true), nil
			})
			source := &scriptedFusionSource{rows: []Value{
				retryTestRowWithKeep(975, false),
				retryTestRowWithKeep(976, true),
			}}
			iterator := builder.build(source, []Value{first, second})
			defer iterator.Close()

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next = (ok=%t, err=%v), want context.Canceled", ok, err)
			}
			if firstCalls != 1 || secondCalls != 0 {
				t.Fatalf("callbacks after cancellation = %d/%d, want 1/0", firstCalls, secondCalls)
			}

			got, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || !ok {
				t.Fatalf("retry Next = (ok=%t, err=%v), want second row", ok, err)
			}
			id, found := got.Field("id")
			if !found || id.String() != "976" {
				t.Fatalf("retry row id=%v found=%t, want 976", id, found)
			}
			if firstCalls != 2 || secondCalls != 1 {
				t.Fatalf("callbacks after retry = %d/%d, want 2/1", firstCalls, secondCalls)
			}
			if source.nextCalls != 2 {
				t.Fatalf("source Next calls=%d, want exactly 2", source.nextCalls)
			}
		})
	}
}

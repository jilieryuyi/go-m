package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-987 combines the two retained-state boundaries: a comparer interruption
// and a retry under a different EvaluationContext. Fallback keys make the
// retained reservation observable independently of the hash index.
func TestDistinctTransientComparerRetryTransfersFallbackBudget(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator, Value, Value) TableRowIterator
		distinct func(TableRowIterator) *distinctTableIterator
	}{
		{
			name: "ordinary-distinct",
			build: func(source TableRowIterator, _, comparer Value) TableRowIterator {
				return &distinctTableIterator{
					inner: source, keyNames: []string{"id"}, comparer: comparer,
					seen: make(map[string]struct{}),
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return it.(*distinctTableIterator) },
		},
		{
			name: "project-filter-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterProjectDistinctTableIterator).distinct },
		},
		{
			name: "filter-project-distinct",
			build: func(source TableRowIterator, predicate, comparer Value) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: source, names: []string{"id"}, predicates: []Value{predicate}, indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, comparer: comparer, seen: make(map[string]struct{})},
				}
			},
			distinct: func(it TableRowIterator) *distinctTableIterator { return &it.(*filterThenProjectDistinctTableIterator).distinct },
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			makeRow := func(id int64) Value {
				return mustRecord(t, RecordField{
					Name: "id",
					Value: ListValue(NumberFromInt64(id), NumberFromInt64(id+1)),
				})
			}
			source := &scriptedFusionSource{rows: []Value{makeRow(1), makeRow(10)}}
			predicateCalls, comparerCalls := 0, 0
			predicate := retryTestFunction("keep-all", func([]Value) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			comparer := retryTestFunction("cancel-once", func([]Value) (Value, error) {
				comparerCalls++
				if comparerCalls == 1 {
					return Value{}, context.Canceled
				}
				return LogicalValue(false), nil
			})
			iterator := builder.build(source, predicate, comparer)
			distinct := builder.distinct(iterator)
			defer iterator.Close()

			firstContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if _, ok, err := iterator.Next(firstContext); err != nil || !ok {
				t.Fatalf("first Next: ok=%t err=%v, want first unique fallback row", ok, err)
			}
			retained := distinct.resourceReservation
			if retained == nil || retained.Bytes() <= tableHashIndexBaseBytes {
				t.Fatalf("retained reservation=%v, want fallback entry bytes", retained)
			}
			firstBytes := firstContext.BytesConsumed()
			if firstBytes < retained.Bytes() {
				t.Fatalf("first context bytes=%d, retained reservation=%d", firstBytes, retained.Bytes())
			}

			if _, ok, err := iterator.Next(firstContext); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("interrupted comparer Next: ok=%t err=%v, want context.Canceled", ok, err)
			}
			if source.closeCalls != 0 || firstContext.BytesConsumed() != firstBytes {
				t.Fatalf("transient failure changed ownership: closes=%d bytes=%d want %d",
					source.closeCalls, firstContext.BytesConsumed(), firstBytes)
			}

			secondContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			second, ok, err := iterator.Next(secondContext)
			if err != nil || !ok {
				t.Fatalf("retry under new context: ok=%t err=%v, want second unique row", ok, err)
			}
			id, found := second.Field("id")
			if !found || id.Kind() != KindList {
				t.Fatalf("retry output id=%v found=%t, want projected list key", id, found)
			}
			if firstContext.BytesConsumed() != 0 || secondContext.BytesConsumed() == 0 {
				t.Fatalf("budget handoff old/new=%d/%d, want 0/nonzero",
					firstContext.BytesConsumed(), secondContext.BytesConsumed())
			}
			if comparerCalls != 2 || predicateCalls != 2 || source.nextCalls != 2 {
				t.Fatalf("calls comparer/predicate/source-next=%d/%d/%d, want 2/2/2",
					comparerCalls, predicateCalls, source.nextCalls)
			}

			if _, ok, err := iterator.Next(secondContext); ok || err != nil {
				t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
			}
			if firstContext.BytesConsumed() != 0 || secondContext.BytesConsumed() != 0 {
				t.Fatalf("EOF leaked retained budget: old/new=%d/%d",
					firstContext.BytesConsumed(), secondContext.BytesConsumed())
			}
			if source.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly one", source.closeCalls)
			}
		})
	}
}

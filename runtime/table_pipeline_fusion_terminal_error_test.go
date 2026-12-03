package runtime

import (
	"errors"
	"testing"
)

func TestFusedDistinctIteratorsCloseOnPermanentPredicateFailure(t *testing.T) {
	predicateErr := errors.New("permanent predicate failure")
	closeErr := errors.New("source close failure")
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	predicate := FunctionValue(&NativeFunction{
		Name: "AlwaysFail",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return Value{}, predicateErr },
	})

	tests := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{
			name: "project-filter-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectDistinctTableIterator{
					inner: inner,
					names: []string{"id"},
					predicates: []Value{predicate},
					indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
		{
			name: "filter-project-distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterThenProjectDistinctTableIterator{
					inner: inner,
					names: []string{"id"},
					predicates: []Value{predicate},
					indexes: []int{0},
					distinct: distinctTableIterator{keyNames: []string{"id"}, seen: make(map[string]struct{})},
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			inner := &fusionCleanupIterator{rows: []Value{row}, closeErr: closeErr}
			iterator := test.build(inner)
			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(err, predicateErr) || !errors.Is(err, closeErr) {
				t.Fatalf("Next = (ok=%t, err=%v), want predicate and cleanup errors", ok, err)
			}
			if inner.closeCalls != 1 {
				t.Fatalf("source Close calls=%d, want exactly once", inner.closeCalls)
			}
			_, ok, retryErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(retryErr, predicateErr) || !errors.Is(retryErr, closeErr) {
				t.Fatalf("Next after terminal failure = (ok=%t, err=%v), want cached terminal result", ok, retryErr)
			}
			if inner.closeCalls != 1 || inner.nextCalls != 1 {
				t.Fatalf("source calls after terminal retry: Next=%d Close=%d, want 1 and 1", inner.nextCalls, inner.closeCalls)
			}
		})
	}
}

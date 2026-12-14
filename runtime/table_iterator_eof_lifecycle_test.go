package runtime

import (
	"errors"
	"testing"
)

type eofCountingTableIterator struct {
	nextCalls int
	closeCalls int
	closeErr error
}

func (it *eofCountingTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, nil
}

func (it *eofCountingTableIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *eofCountingTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersCloseUpstreamOnEOF(t *testing.T) {
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
		isClosed func(TableRowIterator) bool
	}{
		{
			name: "validating",
			build: func(inner TableRowIterator) TableRowIterator {
				return &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*validatingTableIterator).closed },
		},
		{
			name: "filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*filterTableIterator).closed },
		},
		{
			name: "fused filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*fusedFilterTableIterator).closed },
		},
		{
			name: "project filter",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*projectFilterTableIterator).closed },
		},
		{
			name: "filter project",
			build: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner, names: []string{"id"}, outputNames: []string{"id"}, predicates: []Value{Value{kind: KindFunction}}, indexes: []int{0}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*filterProjectTableIterator).closed },
		},
		{
			name: "transform",
			build: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*transformTableIterator).closed },
		},
		{
			name: "distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*distinctTableIterator).closed },
		},
		{
			name: "project distinct",
			build: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, names: []string{"id"}, distinct: distinctTableIterator{seen: make(map[string]struct{})}}
			},
			isClosed: func(v TableRowIterator) bool { return v.(*projectDistinctTableIterator).closed },
		},
	}

	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &eofCountingTableIterator{}
			iterator := test.build(source)

			row, ok, err := iterator.Next(NewEvaluationContext())
			if err != nil || ok || row.IsValid() {
				t.Fatalf("first Next = (%v, %t, %v), want clean EOF", row, ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls at EOF = %d, want 1", source.closeCalls)
			}
			if !test.isClosed(iterator) {
				t.Fatal("wrapper did not enter closed state at EOF")
			}

			row, ok, err = iterator.Next(NewEvaluationContext())
			if err != nil || ok || row.IsValid() {
				t.Fatalf("repeated Next = (%v, %t, %v), want stable EOF", row, ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after repeated Next = %d, want still 1", source.closeCalls)
			}
		})
	}
}

func TestTableIteratorWrappersSurfaceCloseFailureAtEOF(t *testing.T) {
	closeFailure := errors.New("upstream close failed")
	builders := []struct {
		name string
		build func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator { return &validatingTableIterator{inner: inner} }},
		{"filter", func(inner TableRowIterator) TableRowIterator { return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}} }},
		{"fused filter", func(inner TableRowIterator) TableRowIterator { return &fusedFilterTableIterator{inner: inner, predicates: []Value{Value{kind: KindFunction}}} }},
		{"transform", func(inner TableRowIterator) TableRowIterator { return &transformTableIterator{inner: inner, transform: func(v Value, _ *EvaluationContext) (Value, error) { return v, nil }} }},
		{"distinct", func(inner TableRowIterator) TableRowIterator { return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})} }},
		{"project distinct", func(inner TableRowIterator) TableRowIterator { return &projectDistinctTableIterator{inner: inner, distinct: distinctTableIterator{seen: make(map[string]struct{})}} }},
	}
	for _, test := range builders {
		t.Run(test.name, func(t *testing.T) {
			source := &eofCountingTableIterator{closeErr: closeFailure}
			iterator := test.build(source)
			_, ok, err := iterator.Next(NewEvaluationContext())
			if ok || err == nil || !errors.Is(err, closeFailure) {
				t.Fatalf("Next at EOF = (ok=%t, err=%v), want close failure", ok, err)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}
			_, ok, retryErr := iterator.Next(NewEvaluationContext())
			if ok || !errors.Is(retryErr, closeFailure) {
				t.Fatalf("repeated Next = (ok=%t, err=%v), want same close failure", ok, retryErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}

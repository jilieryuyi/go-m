package runtime

import (
	"strings"
	"testing"
)

type panicCloseTableIterator struct {
	closeCalls int
}

func (it *panicCloseTableIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panicCloseTableIterator) Close() error {
	it.closeCalls++
	panic("synthetic upstream close panic")
}

func (it *panicCloseTableIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIteratorWrappersCloseUpstreamExactlyOnceAfterPanic(t *testing.T) {
	tests := []struct {
		name string
		make func(TableRowIterator) TableRowIterator
	}{
		{
			name: "validating",
			make: func(inner TableRowIterator) TableRowIterator {
				return &validatingTableIterator{inner: inner, columns: []TableColumn{{Name: "id"}}}
			},
		},
		{
			name: "filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &filterTableIterator{inner: inner, predicate: Value{kind: KindFunction}}
			},
		},
		{
			name: "fused filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &fusedFilterTableIterator{inner: inner, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "project filter",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectFilterTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "filter project",
			make: func(inner TableRowIterator) TableRowIterator {
				return &filterProjectTableIterator{inner: inner, names: []string{"id"}, predicates: []Value{{kind: KindFunction}}}
			},
		},
		{
			name: "transform",
			make: func(inner TableRowIterator) TableRowIterator {
				return &transformTableIterator{inner: inner, transform: func(Value, *EvaluationContext) (Value, error) { return Value{}, nil }}
			},
		},
		{
			name: "distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
			},
		},
		{
			name: "project distinct",
			make: func(inner TableRowIterator) TableRowIterator {
				return &projectDistinctTableIterator{inner: inner, names: []string{"id"}}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			source := &panicCloseTableIterator{}
			iterator := test.make(source)

			firstErr := iterator.Close()
			if firstErr == nil || !strings.Contains(firstErr.Error(), "synthetic upstream close panic") {
				t.Fatalf("first Close error = %v, want recovered upstream panic", firstErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls = %d, want 1", source.closeCalls)
			}

			secondErr := iterator.Close()
			if secondErr == nil || !strings.Contains(secondErr.Error(), "synthetic upstream close panic") {
				t.Fatalf("second Close error = %v, want stable original cleanup error", secondErr)
			}
			if source.closeCalls != 1 {
				t.Fatalf("upstream Close calls after retry = %d, want still 1", source.closeCalls)
			}
		})
	}
}

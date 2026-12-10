package runtime

import (
	"errors"
	"strings"
	"testing"
)

type p1972EOFWithCloseErrorIterator struct {
	closeErr error
}

func (*p1972EOFWithCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *p1972EOFWithCloseErrorIterator) Close() error {
	return it.closeErr
}

// P10-1972: EOF is not an operation failure. A child Close error must remain
// solely in the cleanup channel; caching it in terminalErr makes subsequent
// closed-state Next calls join the same cause twice.
func TestEOFChildCloseErrorIsNotDuplicatedByClosedNext(t *testing.T) {
	builders := []struct {
		name string
		wrap func(TableRowIterator) TableRowIterator
	}{
		{"validating", func(inner TableRowIterator) TableRowIterator {
			return &validatingTableIterator{inner: inner}
		}},
		{"filter", func(inner TableRowIterator) TableRowIterator {
			return &filterTableIterator{inner: inner}
		}},
		{"fused-filter", func(inner TableRowIterator) TableRowIterator {
			return &fusedFilterTableIterator{inner: inner}
		}},
		{"project-filter", func(inner TableRowIterator) TableRowIterator {
			return &projectFilterTableIterator{inner: inner}
		}},
		{"filter-project", func(inner TableRowIterator) TableRowIterator {
			return &filterProjectTableIterator{inner: inner}
		}},
		{"transform", func(inner TableRowIterator) TableRowIterator {
			return &transformTableIterator{inner: inner, label: "Transform"}
		}},
		{"distinct", func(inner TableRowIterator) TableRowIterator {
			return &distinctTableIterator{inner: inner, seen: make(map[string]struct{})}
		}},
		{"project-distinct", func(inner TableRowIterator) TableRowIterator {
			return &projectDistinctTableIterator{
				inner: inner,
				distinct: distinctTableIterator{seen: make(map[string]struct{})},
			}
		}},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			closeErr := errors.New("injected EOF child close failure")
			iterator := builder.wrap(&p1972EOFWithCloseErrorIterator{closeErr: closeErr})

			_, ok, firstErr := iterator.Next(NewEvaluationContext())
			if ok {
				t.Fatal("Next returned a row after source EOF")
			}
			if !errors.Is(firstErr, closeErr) {
				t.Fatalf("first Next error=%v, want child close cause", firstErr)
			}
			if got := strings.Count(firstErr.Error(), closeErr.Error()); got != 1 {
				t.Fatalf("first Next contains child close cause %d times, want 1: %v", got, firstErr)
			}

			_, ok, secondErr := iterator.Next(NewEvaluationContext())
			if ok {
				t.Fatal("closed Next returned a row")
			}
			if !errors.Is(secondErr, closeErr) {
				t.Fatalf("closed Next error=%v, want child close cause", secondErr)
			}
			if got := strings.Count(secondErr.Error(), closeErr.Error()); got != 1 {
				t.Fatalf("closed Next contains child close cause %d times, want 1: %v", got, secondErr)
			}
		})
	}
}

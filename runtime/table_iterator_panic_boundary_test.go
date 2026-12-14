package runtime

import (
	"errors"
	"strings"
	"testing"
)

type iteratorPanicBoundarySource struct {
	closeErr error
	closeCalls int
}

func (it *iteratorPanicBoundarySource) Next(*EvaluationContext) (Value, bool, error) {
	panic("wrapped source exploded")
}

func (it *iteratorPanicBoundarySource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *iteratorPanicBoundarySource) tableIteratorCleanupPending() bool { return false }

func assertIteratorPanicBoundary(t *testing.T, iterator TableRowIterator, source *iteratorPanicBoundarySource, closeErr error) {
	t.Helper()
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil {
		t.Fatalf("Next() = (ok=%v, err=%v), want contained source panic", ok, err)
	}
	if !strings.Contains(err.Error(), "table iterator Next panicked: wrapped source exploded") {
		t.Fatalf("Next() error = %v, want panic diagnostic", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Next() error = %v, want source cleanup failure", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
}

func TestTransformColumnsIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("transform-columns source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &transformColumnsTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

func TestFilterProjectDistinctIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("filter-project-distinct source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &filterProjectDistinctTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

func TestFilterThenProjectDistinctIteratorContainsSourceNextPanic(t *testing.T) {
	closeErr := errors.New("filter-then-project-distinct source close failed")
	source := &iteratorPanicBoundarySource{closeErr: closeErr}
	iterator := &filterThenProjectDistinctTableIterator{inner: source}
	assertIteratorPanicBoundary(t, iterator, source, closeErr)
}

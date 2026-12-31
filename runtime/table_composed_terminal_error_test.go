package runtime

import (
	"errors"
	"testing"
)

type p848TerminalErrorIterator struct {
	row Value
	delivered bool
	closeCalls int
	closeErr error
}

func (it *p848TerminalErrorIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	if it.delivered { return Value{}, false, nil }
	it.delivered = true
	return it.row, true, nil
}
func (it *p848TerminalErrorIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p848TerminalErrorIterator) tableIteratorCleanupPending() bool { return false }

// P8-48: permanent callback failures must retain their cause while cleanup
// crosses Filter and Distinct wrappers. Retrying a terminal iterator must not
// rerun user code or close the source a second time.
func TestComposedFilterDistinctPreservesPermanentErrorAndClosesOnce(t *testing.T) {
	callbackFailure := errors.New("predicate source evaluation failed")
	closeFailure := errors.New("source cleanup failed")
	sourceIterator := &p848TerminalErrorIterator{row: retryTestRow(9), closeErr: closeFailure}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }

	predicateCalls := 0
	predicate := retryTestFunction("permanent-failure", func([]Value) (Value, error) {
		predicateCalls++
		return Value{}, callbackFailure
	})
	filtered, err := source.SelectRowsLazy(predicate)
	if err != nil { t.Fatal(err) }
	distinct, err := filtered.DistinctLazy()
	if err != nil { t.Fatal(err) }
	iterator, err := distinct.Iterate()
	if err != nil { t.Fatal(err) }

	_, hasRow, firstErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(firstErr, callbackFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("first Next=(hasRow=%v, err=%v), want callback and cleanup causes", hasRow, firstErr)
	}
	_, hasRow, secondErr := iterator.Next(NewEvaluationContext())
	if hasRow || !errors.Is(secondErr, callbackFailure) || !errors.Is(secondErr, closeFailure) {
		t.Fatalf("terminal Next=(hasRow=%v, err=%v), want same terminal causes", hasRow, secondErr)
	}
	if predicateCalls != 1 { t.Fatalf("predicate calls=%d, want 1", predicateCalls) }
	if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls=%d, want 1", sourceIterator.closeCalls) }
	if err := iterator.Close(); err == nil || !errors.Is(err, closeFailure) {
		t.Fatalf("Close after terminal error=%v, want cached cleanup error", err)
	}
	if sourceIterator.closeCalls != 1 { t.Fatalf("source Close calls after repeated cleanup=%d, want 1", sourceIterator.closeCalls) }
}

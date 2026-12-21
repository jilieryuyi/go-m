package runtime

import (
	"errors"
	"testing"
)

type p8206FailingTableSource struct {
	nextErr error
	closeErr error
	nextCalls int
	closeCalls int
}

func (it *p8206FailingTableSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	return Value{}, false, it.nextErr
}

func (it *p8206FailingTableSource) Close() error {
	it.closeCalls++
	return it.closeErr
}

func (it *p8206FailingTableSource) tableIteratorCleanupPending() bool { return false }

func TestFilterProjectDistinctJoinsReadAndCloseFailures(t *testing.T) {
	readFailure := errors.New("pipeline source read failed")
	closeFailure := errors.New("pipeline source close failed")
	source := &p8206FailingTableSource{nextErr: readFailure, closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "region", TypeName: "text"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	predicate := FunctionValue(&NativeFunction{
		Name: "P8206KeepRow",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return LogicalValue(true), nil },
	})
	filtered, err := table.SelectRowsLazy(predicate)
	if err != nil {
		t.Fatal(err)
	}
	projected, err := filtered.SelectColumnsLazy([]string{"region"})
	if err != nil {
		t.Fatal(err)
	}
	distinct, err := projected.DistinctLazy()
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := distinct.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, readFailure) || !errors.Is(firstErr, closeFailure) {
		t.Fatalf("Next()=(ok=%t, err=%v), want both read and close failures", ok, firstErr)
	}
	_, ok, retryErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(retryErr, readFailure) || !errors.Is(retryErr, closeFailure) {
		t.Fatalf("repeated Next()=(ok=%t, err=%v), want both cached failures", ok, retryErr)
	}
	if closeErr := iterator.Close(); !errors.Is(closeErr, closeFailure) {
		t.Fatalf("Close()=%v, want cached close failure", closeErr)
	}
	if source.nextCalls != 1 || source.closeCalls != 1 {
		t.Fatalf("source calls Next=%d Close=%d, want 1/1", source.nextCalls, source.closeCalls)
	}
}

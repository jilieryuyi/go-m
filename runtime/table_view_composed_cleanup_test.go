package runtime

import (
	"context"
	"errors"
	"testing"
)


func TestTableViewCompositionCloseBeforeFirstNextDoesNotOpenSource(t *testing.T) {
	source := tableViewTestSource(t)
	openCalls := 0
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		openCalls++
		return &tableViewSingleRowCloseIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("close before first Next: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated close before first Next: %v", err)
	}
	if openCalls != 0 {
		t.Fatalf("lazy source open calls=%d, want 0", openCalls)
	}
}

func TestTableViewCompositionExplicitCloseReleasesOpenedSourceOnce(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(81)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewSingleRowCloseIterator{row: row}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, nextErr := iterator.Next(NewEvaluationContext()); nextErr != nil || !ok {
		t.Fatalf("first Next ok=%v err=%v, want one row", ok, nextErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("explicit close: %v", err)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("repeated close: %v", err)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("source Next=%d Close=%d, want 1/1", inner.nextCalls, inner.closeCalls)
	}
}

func TestTableViewTransformRowsCompositionClosesSourceAtEOF(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(82)})
	if err != nil {
		t.Fatal(err)
	}
	inner := &tableViewSingleRowCloseIterator{row: row}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedCleanupIdentity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			transformCalls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(view), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("first item: %v", err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); err == nil {
		t.Fatal("demand beyond the single row succeeded")
	}
	if _, err := result.ListItem(NewEvaluationContext(), 2); err == nil {
		t.Fatal("repeated demand beyond EOF succeeded")
	}
	if inner.nextCalls != 2 || inner.closeCalls != 1 || transformCalls != 1 {
		t.Fatalf("source Next=%d Close=%d transform=%d, want 2/1/1", inner.nextCalls, inner.closeCalls, transformCalls)
	}
}

func TestTableViewTransformRowsCompositionPreservesReadAndCloseFailures(t *testing.T) {
	source := tableViewTestSource(t)
	readErr := errors.New("composed source read failed")
	closeErr := errors.New("composed source close failed")
	inner := &tableViewPermanentErrorIterator{err: readErr, closeErr: closeErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedFailureIdentity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			transformCalls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(view), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, demandErr := result.ListItem(NewEvaluationContext(), 0)
		if !errors.Is(demandErr, readErr) || !errors.Is(demandErr, closeErr) {
			t.Fatalf("demand %d error=%v, want both read and close failures", attempt+1, demandErr)
		}
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 || transformCalls != 0 {
		t.Fatalf("source Next=%d Close=%d transform=%d, want 1/1/0", inner.nextCalls, inner.closeCalls, transformCalls)
	}
}

func TestTableViewTransformRowsCompositionReplaysCloseFailureAfterEOF(t *testing.T) {
	source := tableViewTestSource(t)
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(83)})
	if err != nil {
		t.Fatal(err)
	}
	closeErr := errors.New("successful EOF cleanup failed")
	inner := &tableViewSingleRowCloseIterator{row: row, closeErr: closeErr}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	transformCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "test.composedEOFWithCloseFailure",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			transformCalls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(view), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("first item: %v", err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		_, demandErr := result.ListItem(NewEvaluationContext(), 1)
		if !errors.Is(demandErr, closeErr) {
			t.Fatalf("EOF demand %d error=%v, want close failure", attempt+1, demandErr)
		}
	}
	if inner.nextCalls != 2 || inner.closeCalls != 1 || transformCalls != 1 {
		t.Fatalf("source Next=%d Close=%d transform=%d, want 2/1/1", inner.nextCalls, inner.closeCalls, transformCalls)
	}
}

type tableViewCancelAtEOFIterator struct {
	cancel context.CancelFunc
	nextCalls int
	closeCalls int
}

func (it *tableViewCancelAtEOFIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	it.cancel()
	return Value{}, false, nil
}

func (it *tableViewCancelAtEOFIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *tableViewCancelAtEOFIterator) tableIteratorCleanupPending() bool { return false }

func TestTableViewCommitsEOFAndClosesWhenSourceCancelsDuringEOF(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	source := tableViewTestSource(t)
	inner := &tableViewCancelAtEOFIterator{cancel: cancel}
	rows, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		return inner, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	view := tableViewForComposition(t, source, rows)
	iterator, err := view.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	row, ok, nextErr := iterator.Next(NewEvaluationContextWithContext(host))
	if nextErr != nil || ok {
		t.Fatalf("EOF Next row=%v ok=%v err=%v, want committed EOF", row, ok, nextErr)
	}
	if inner.nextCalls != 1 || inner.closeCalls != 1 {
		t.Fatalf("source Next=%d Close=%d, want 1/1", inner.nextCalls, inner.closeCalls)
	}
}

package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTableTransformRowsOpensSourceOnlyOnFirstDemand(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	opens := 0
	closes := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{
			rows: []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableTransformRows([]Value{
		TableValue(table),
		FunctionValue(&NativeFunction{
			Name: "Identity",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func(args []Value) (Value, error) { return args[0], nil },
		}),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 || closes != 0 {
		t.Fatalf("before demand: opens=%d closes=%d; want 0/0", opens, closes)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatal(err)
	}
	if opens != 1 {
		t.Fatalf("opens after first demand = %d, want 1", opens)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); err == nil {
		t.Fatal("read beyond end succeeded")
	}
	if closes != 1 {
		t.Fatalf("closes after exhaustion = %d, want 1", closes)
	}
}

type countingTransformRowsIterator struct {
	rows []Value
	index int
	onClose func()
}

func (it *countingTransformRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *countingTransformRowsIterator) Close() error {
	if it.onClose != nil {
		it.onClose()
	}
	return nil
}


func TestTableTransformRowsClosesSourceAfterTerminalTransformError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	closes := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &countingTransformRowsIterator{
			rows: []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("transform failed")
	result, err := tableTransformRows([]Value{
		TableValue(table),
		FunctionValue(&NativeFunction{
			Name: "Fail",
			Parameters: []NativeParameter{{Name: "row"}},
			Implementation: func([]Value) (Value, error) { return Value{}, failure },
		}),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
		t.Fatalf("TransformRows error = %v, want %v", err, failure)
	}
	if closes != 1 {
		t.Fatalf("source close count = %d, want exactly once", closes)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
		t.Fatalf("cached TransformRows error = %v, want %v", err, failure)
	}
	if closes != 1 {
		t.Fatalf("source close count after cached error = %d, want exactly once", closes)
	}
}

func TestTableTransformRowsClosesSourceAfterTerminalIteratorError(t *testing.T) {
	closes := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &failingTransformRowsIterator{
			err: errors.New("source failed"),
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected source iterator error")
	}
	if closes != 1 {
		t.Fatalf("source close count = %d, want exactly once", closes)
	}
}

type failingTransformRowsIterator struct {
	err error
	onClose func()
}

func (it *failingTransformRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, it.err
}

func (it *failingTransformRowsIterator) Close() error {
	if it.onClose != nil {
		it.onClose()
	}
	return nil
}


func TestTableTransformRowsCancellationBeforeDemandDoesNotOpenSource(t *testing.T) {
	opens := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	if _, err := result.ListItem(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListItem error = %v, want context.Canceled", err)
	}
	if opens != 0 {
		t.Fatalf("source iterator opened %d times after canceled pre-demand read; want 0", opens)
	}
}

func TestTableTransformRowsPropagatesSourceCloseError(t *testing.T) {
	closeFailure := errors.New("close failed")
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return &closeErrorTransformRowsIterator{closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, closeFailure) {
		t.Fatalf("exhaustion error = %v, want close error %v", err, closeFailure)
	}
}

type closeErrorTransformRowsIterator struct {
	closeErr error
}

func (it *closeErrorTransformRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *closeErrorTransformRowsIterator) Close() error {
	return it.closeErr
}


func TestTableTransformRowsContainsSourceNextPanic(t *testing.T) {
	closeFailure := errors.New("TransformRows source close failed")
	source := &panicTransformRowsIterator{closeErr: closeFailure}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := result.ListItem(NewEvaluationContext(), 0)
	if readErr == nil || !strings.Contains(readErr.Error(), "table iterator Next panicked: transform-rows source exploded") {
		t.Fatalf("ListItem error = %v, want contained source panic", readErr)
	}
	if !errors.Is(readErr, closeFailure) {
		t.Fatalf("ListItem error = %v, want source close error", readErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
	_, repeatedErr := result.ListItem(NewEvaluationContext(), 0)
	if repeatedErr == nil || !strings.Contains(repeatedErr.Error(), "transform-rows source exploded") {
		t.Fatalf("repeated ListItem error = %v, want cached panic diagnostic", repeatedErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls after replay = %d, want exactly once", source.closeCalls)
	}
}

func TestTableTransformRowsContainsSourceClosePanic(t *testing.T) {
	source := &panicTransformRowsCloseIterator{}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	result, err := tableTransformRows([]Value{TableValue(table), identity}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := result.ListItem(NewEvaluationContext(), 0)
	if readErr == nil || !strings.Contains(readErr.Error(), "table iterator Close panicked: transform-rows close exploded") {
		t.Fatalf("ListItem error = %v, want contained Close panic", readErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly once", source.closeCalls)
	}
}

type panicTransformRowsIterator struct {
	closeErr error
	closeCalls int
}

func (it *panicTransformRowsIterator) Next(*EvaluationContext) (Value, bool, error) {
	panic("transform-rows source exploded")
}

func (it *panicTransformRowsIterator) Close() error {
	it.closeCalls++
	return it.closeErr
}

type panicTransformRowsCloseIterator struct {
	closeCalls int
}

func (it *panicTransformRowsCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *panicTransformRowsCloseIterator) Close() error {
	it.closeCalls++
	panic("transform-rows close exploded")
}

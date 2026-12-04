package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-38: TransformColumns must keep its source row when a cell callback
// returns a transient context error, then publish the transformed row once.
func TestTransformColumnsRetriesTransientCellCallbackOnPendingRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(38)})
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{
			rows: []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	callbackCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "RetryCellTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			if callbackCalls == 1 {
				return Value{}, context.Canceled
			}
			number, ok := args[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return NumberFromInt64(number.Num().Int64() + 1), nil
		},
	})
	result, err := source.TransformColumnsLazy(
		[]TableColumnTransform{{Column: "amount", Function: transform}},
		Value{},
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if opens != 1 || callbackCalls != 0 {
		t.Fatalf("before demand: opens=%d callbackCalls=%d; want 1/0", opens, callbackCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v); want transient cancellation", ok, err)
	}
	if opens != 1 || callbackCalls != 1 || closes != 0 {
		t.Fatalf("after transient failure: opens=%d callbackCalls=%d closes=%d; want 1/1/0", opens, callbackCalls, closes)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v); want one row", ok, err)
	}
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "39" {
		t.Fatalf("retried amount = %v, found=%v, err=%v; want 39", value, found, err)
	}
	if callbackCalls != 2 || opens != 1 {
		t.Fatalf("after retry: callbackCalls=%d opens=%d; want 2/1", callbackCalls, opens)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v); want clean exhaustion", ok, err)
	}
	if closes != 1 {
		t.Fatalf("source close count = %d; want exactly 1", closes)
	}
}

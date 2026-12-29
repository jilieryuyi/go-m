package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTransformColumnsRetainsMaterializedFieldsWhenFinalThunkCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	fieldCalls := 0
	row := lazyRecordValue([]LazyRecordField{{
		Name: "amount",
		Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			fieldCalls++
			cancel()
			return NumberFromInt64(10), nil
		}),
	}})
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		return &countingTransformRowsIterator{rows: []Value{row}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	callbackCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "TransformAfterFieldSnapshot",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			number, ok := args[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return NumberFromInt64(number.Num().Int64() + 1), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "amount", Function: transform}}, Value{})
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after field materialization", ok, err)
	}
	if fieldCalls != 1 || callbackCalls != 0 {
		t.Fatalf("after cancellation: field calls=%d callback calls=%d, want 1/0", fieldCalls, callbackCalls)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err)
	}
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "11" {
		t.Fatalf("retried amount=%v found=%v err=%v, want 11", value, found, err)
	}
	if fieldCalls != 1 || callbackCalls != 1 {
		t.Fatalf("after retry: field calls=%d callback calls=%d, want 1/1", fieldCalls, callbackCalls)
	}
}

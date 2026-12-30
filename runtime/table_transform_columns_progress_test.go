package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// P8-39: a later cell failure must not replay earlier successful cell callbacks.
func TestTransformColumnsMultiCellRetryDoesNotReplayCompletedCells(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "first", Value: NumberFromInt64(1)},
		RecordField{Name: "second", Value: NumberFromInt64(2)},
	)
	opens, closes := 0, 0
	source, err := NewLazyTable(
		[]TableColumn{{Name: "first"}, {Name: "second"}},
		func() (TableRowIterator, error) {
			opens++
			return &countingTransformRowsIterator{
				rows: []Value{row},
				onClose: func() { closes++ },
			}, nil
		},
	)
	if err != nil { t.Fatal(err) }

	firstCalls, secondCalls := 0, 0
	first := FunctionValue(&NativeFunction{
		Name: "FirstCell",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			firstCalls++
			n, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 10), nil
		},
	})
	second := FunctionValue(&NativeFunction{
		Name: "SecondCell",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			secondCalls++
			if secondCalls == 1 { return Value{}, fmt.Errorf("second cell callback: %w", context.Canceled) }
			n, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 20), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{
		{Column: "first", Function: first},
		{Column: "second", Function: second},
	}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient cancellation", ok, err)
	}
	if firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("calls after failure = first:%d second:%d, want 1/1", firstCalls, secondCalls)
	}
	if opens != 1 || closes != 0 {
		t.Fatalf("source lifecycle after failure = opens:%d closes:%d, want 1/0", opens, closes)
	}

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	firstValue, found, err := got.FieldWithContext("first", NewEvaluationContext())
	if err != nil || !found || firstValue.String() != "11" {
		t.Fatalf("first transformed value = %v found=%v err=%v, want 11", firstValue, found, err)
	}
	secondValue, found, err := got.FieldWithContext("second", NewEvaluationContext())
	if err != nil || !found || secondValue.String() != "22" {
		t.Fatalf("second transformed value = %v found=%v err=%v, want 22", secondValue, found, err)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("calls after retry = first:%d second:%d, want 1/2", firstCalls, secondCalls)
	}
	if opens != 1 { t.Fatalf("source reopened = %d, want 1", opens) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("EOF = (ok=%v, err=%v), want clean exhaustion", ok, err)
	}
	if closes != 1 { t.Fatalf("source close count = %d, want 1", closes) }
}

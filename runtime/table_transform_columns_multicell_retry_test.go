package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTransformColumnsCancellationErrorDoesNotReplayCommittedEarlierCells(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "left", Value: NumberFromInt64(10)},
		RecordField{Name: "right", Value: NumberFromInt64(20)},
	)
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "left"}, {Name: "right"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{rows: []Value{row}, onClose: func() { closes++ }}, nil
	})
	if err != nil { t.Fatal(err) }
	host, cancel := context.WithCancel(context.Background())
	leftCalls, rightCalls := 0, 0
	left := FunctionValue(&NativeFunction{
		Name: "CommitLeftBeforeRightFailure",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			leftCalls++
		n, ok := args[0].Number(); if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 1), nil
		},
	})
	right := FunctionValue(&NativeFunction{
		Name: "CancelRightThenRetry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			rightCalls++
			if rightCalls == 1 { cancel(); return Value{}, errors.New("right callback canceled and failed") }
			n, ok := args[0].Number(); if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 2), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "left", Function: left}, {Column: "right", Function: right}}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate(); if err != nil { t.Fatal(err) }; defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContextWithLimits(host, 100, 4096)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation", ok, err)
	}
	if leftCalls != 1 || rightCalls != 1 { t.Fatalf("callbacks after cancellation = %d/%d, want 1/1", leftCalls, rightCalls) }
	if opens != 1 || closes != 0 { t.Fatalf("source lifecycle after cancellation = %d/%d, want 1/0", opens, closes) }
	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 4096))
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%t, err=%v), want row", ok, err) }
	for name, want := range map[string]string{"left": "11", "right": "22"} {
		value, found, fieldErr := got.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want { t.Fatalf("%s = %v found=%t err=%v, want %s", name, value, found, fieldErr, want) }
	}
	if leftCalls != 1 || rightCalls != 2 { t.Fatalf("callbacks after retry = %d/%d, want 1/2", leftCalls, rightCalls) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err) }
	if opens != 1 || closes != 1 { t.Fatalf("source lifecycle at EOF = %d/%d, want 1/1", opens, closes) }
}
package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTransformColumnsWorkingSetSurvivesBudgetFailureAndContextSwitches(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "left", Value: NumberFromInt64(10)},
		RecordField{Name: "right", Value: NumberFromInt64(20)},
	)
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "left"}, {Name: "right"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{
			rows: []Value{row},
			onClose: func() { closes++ },
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	leftCalls, rightCalls := 0, 0
	leftTransform := FunctionValue(&NativeFunction{
		Name: "TransformLeftThenCancel",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			leftCalls++
			number, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			cancel()
			return NumberFromInt64(number.Num().Int64() + 1), nil
		},
	})
	rightTransform := FunctionValue(&NativeFunction{
		Name: "TransformRightOnRetry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			rightCalls++
			number, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(number.Num().Int64() + 2), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{
		{Column: "left", Function: leftTransform},
		{Column: "right", Function: rightTransform},
	}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	undersized := NewEvaluationContextWithLimits(nil, 100, 32)
	if _, ok, err := iterator.Next(undersized); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized Next: ok=%t err=%v, want retryable byte-limit error", ok, err)
	}
	if opens != 1 || closes != 0 || leftCalls != 0 || rightCalls != 0 {
		t.Fatalf("after rejected working set: opens=%d closes=%d callbacks=%d/%d, want 1/0/0/0",
			opens, closes, leftCalls, rightCalls)
	}
	if got := undersized.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes, want 0", got)
	}

	canceledOwner := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(canceledOwner); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceling Next: ok=%t err=%v, want context.Canceled", ok, err)
	}
	if leftCalls != 1 || rightCalls != 0 {
		t.Fatalf("callbacks after cancellation: left=%d right=%d, want 1/0", leftCalls, rightCalls)
	}
	if got := canceledOwner.BytesConsumed(); got != 0 {
		t.Fatalf("temporary working set leaked after cancellation: %d bytes", got)
	}

	retryOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	got, ok, err := iterator.Next(retryOwner)
	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v, want transformed row", ok, err)
	}
	for column, want := range map[string]string{"left": "11", "right": "22"} {
		value, found, fieldErr := got.FieldWithContext(column, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("column %q = %v found=%t err=%v, want %s", column, value, found, fieldErr, want)
		}
	}
	if leftCalls != 1 || rightCalls != 1 {
		t.Fatalf("callbacks after retry: left=%d right=%d, want exactly 1 each", leftCalls, rightCalls)
	}
	if got := retryOwner.BytesConsumed(); got != 0 {
		t.Fatalf("temporary working set retained after successful row: %d bytes", got)
	}

	finalOwner := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, ok, err := iterator.Next(finalOwner); err != nil || ok {
		t.Fatalf("EOF Next: ok=%t err=%v, want clean EOF", ok, err)
	}
	if opens != 1 || closes != 1 {
		t.Fatalf("source lifecycle after EOF: opens=%d closes=%d, want 1/1", opens, closes)
	}
	for name, ctx := range map[string]*EvaluationContext{
		"undersized": undersized, "canceled": canceledOwner, "retry": retryOwner, "final": finalOwner,
	} {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("%s context retains %d bytes after EOF, want 0", name, got)
		}
	}
}

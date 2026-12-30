package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTransformColumnsCancellationTakesPrecedenceOverCallbackError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(40)})
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{rows: []Value{row}, onClose: func() { closes++ }}, nil
	})
	if err != nil { t.Fatal(err) }
	host, cancel := context.WithCancel(context.Background())
	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "CancelAndFailTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			if calls == 1 { cancel(); return Value{}, errors.New("callback failed while canceling") }
			n, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return NumberFromInt64(n.Num().Int64() + 2), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "amount", Function: transform}}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	first := NewEvaluationContextWithLimits(host, 100, 4096)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next = (ok=%t, err=%v), want context.Canceled", ok, err)
	}
	if calls != 1 { t.Fatalf("callback calls after cancellation = %d, want 1", calls) }
	if opens != 1 || closes != 0 { t.Fatalf("source lifecycle after cancellation: opens=%d closes=%d, want 1/0", opens, closes) }
	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 100, 4096))
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%t, err=%v), want row", ok, err) }
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "42" { t.Fatalf("retried amount = %v found=%t err=%v, want 42", value, found, err) }
	if calls != 2 { t.Fatalf("callback calls after retry = %d, want 2", calls) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok { t.Fatalf("EOF = (ok=%t, err=%v), want clean EOF", ok, err) }
	if opens != 1 || closes != 1 { t.Fatalf("source lifecycle at EOF: opens=%d closes=%d, want 1/1", opens, closes) }
}
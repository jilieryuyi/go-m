package runtime

import (
	"context"
	"testing"
)

// P8-40: the per-cell cursor must advance before observing cancellation after
// a successful transform callback, so retry publishes the saved cell value.
func TestTransformColumnsCommitsSuccessfulCellBeforeCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(40)})
	source, err := NewLazyTable([]TableColumn{{Name: "amount"}}, func() (TableRowIterator, error) {
		return &countingTransformRowsIterator{rows: []Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	first := NewEvaluationContextWithLimits(host, 1024, 1024)
	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "CancelAfterCellTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			n, ok := args[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			cancel()
			return NumberFromInt64(n.Num().Int64() + 1), nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{{Column: "amount", Function: transform}}, Value{})
	if err != nil { t.Fatal(err) }
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	if _, ok, err := iterator.Next(first); ok || err == nil {
		t.Fatalf("first Next = (ok=%v, err=%v), want cancellation after callback success", ok, err)
	}
	if calls != 1 { t.Fatalf("callback calls after cancellation = %d, want 1", calls) }

	got, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err) }
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "41" {
		t.Fatalf("retried cell = %v found=%v err=%v, want 41", value, found, err)
	}
	if calls != 1 { t.Fatalf("callback reran after completion = %d, want 1", calls) }
}

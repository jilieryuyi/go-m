package runtime

import (
	"context"
	"errors"
	"testing"
)

type transformRowsCancelOnYieldSource struct {
	row Value
	cancel context.CancelFunc
	nextCalls int
	closeCalls int
	delivered bool
}

func (it *transformRowsCancelOnYieldSource) Next(*EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if it.delivered {
		return Value{}, false, nil
	}
	it.delivered = true
	it.cancel()
	return it.row, true, nil
}

func (it *transformRowsCancelOnYieldSource) Close() error {
	it.closeCalls++
	return nil
}

func TestTableTransformRowsRetainsYieldedRowWhenSourceCancelsConsumer(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(61)})
	host, cancel := context.WithCancel(context.Background())
	source := &transformRowsCancelOnYieldSource{row: row, cancel: cancel}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	callbackCalls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "CancelBoundaryTransform",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			value, found, fieldErr := args[0].FieldWithContext("id", NewEvaluationContext())
			if fieldErr != nil { return Value{}, fieldErr }
			if !found { return Value{}, errors.New("id field missing") }
			return value, nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(table), transform}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first demand error=%v, want context.Canceled", err)
	}
	if callbackCalls != 0 {
		t.Fatalf("callback calls after cancellation=%d, want 0", callbackCalls)
	}
	if source.nextCalls != 1 {
		t.Fatalf("source Next calls after cancellation=%d, want 1", source.nextCalls)
	}

	got, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "61" {
		t.Fatalf("resumed item=%v err=%v, want 61", got, err)
	}
	if callbackCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("after resume callback calls=%d source Next calls=%d, want 1/1", callbackCalls, source.nextCalls)
	}
	if source.closeCalls != 0 {
		t.Fatalf("source closed before EOF=%d, want 0", source.closeCalls)
	}
}

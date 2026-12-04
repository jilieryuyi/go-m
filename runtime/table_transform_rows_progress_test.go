package runtime

import (
	"context"
	"testing"
)

// P8-40: a callback that returns successfully just as its caller is canceled
// must publish its completed result on retry without executing the callback again.
func TestTransformRowsPublishesCompletedCallbackAfterCancellation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(40)})
	opens, closes := 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &countingTransformRowsIterator{rows: []Value{row}, onClose: func() { closes++ }}, nil
	})
	if err != nil { t.Fatal(err) }

	callbackCalls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "CancelAfterTransformRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			id, found, err := args[0].FieldWithContext("id", NewEvaluationContext())
			if err != nil { return Value{}, err }
			if !found { return Value{}, ErrUnknownBinding }
			return id, nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(source), callback}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	first := NewEvaluationContextWithLimits(host, 1024, 1024)
	// Cancel from inside the callback after the value has been computed. The
	// callback itself returns success; the iterator notices cancellation only
	// after storing the result in its pending-result slot.
	callbackValue := FunctionValue(&NativeFunction{
		Name: "CancelAfterCompute",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			id, found, err := args[0].FieldWithContext("id", NewEvaluationContext())
			if err != nil { return Value{}, err }
			if !found { return Value{}, ErrUnknownBinding }
			cancel()
			return id, nil
		},
	})
	result, err = tableTransformRows([]Value{TableValue(source), callbackValue}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if _, err := result.ListItem(first, 0); err == nil {
		t.Fatal("first demand unexpectedly succeeded after callback canceled its host context")
	}
	if callbackCalls != 1 { t.Fatalf("callback calls after cancellation = %d, want 1", callbackCalls) }
	if opens != 1 || closes != 0 { t.Fatalf("source lifecycle = opens:%d closes:%d, want 1/0", opens, closes) }

	got, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "40" { t.Fatalf("retry item = %v, err=%v; want 40", got, err) }
	if callbackCalls != 1 { t.Fatalf("callback reran after successful completion: calls=%d, want 1", callbackCalls) }
	if opens != 1 { t.Fatalf("source reopened = %d, want 1", opens) }
	_ = first
}

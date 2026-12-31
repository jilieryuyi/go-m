package runtime

import (
	"context"
	"errors"
	"testing"
)

// P8-37: TransformRows must preserve the source row when the user callback
// fails transiently, and retry the callback without advancing the source.
func TestTableTransformRowsRetriesTransientCallbackOnPendingRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(37)})
	opens, nextCalls, closes := 0, 0, 0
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

	callbackCalls := 0
	callback := FunctionValue(&NativeFunction{
		Name: "RetryTransformRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			if callbackCalls == 1 {
				return Value{}, context.Canceled
			}
			id, found, fieldErr := args[0].FieldWithContext("id", NewEvaluationContext())
			if fieldErr != nil || !found {
				return Value{}, errors.Join(fieldErr, errors.New("id field missing"))
			}
			return id, nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(table), callback}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 || callbackCalls != 0 {
		t.Fatalf("construction was eager: opens=%d callbackCalls=%d", opens, callbackCalls)
	}

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first demand error = %v, want context.Canceled", err)
	}
	if opens != 1 || callbackCalls != 1 {
		t.Fatalf("after transient error: opens=%d callbackCalls=%d, want 1/1", opens, callbackCalls)
	}
	if closes != 0 {
		t.Fatalf("source closed after transient callback error: %d, want 0", closes)
	}

	got, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "37" {
		t.Fatalf("retried item = %s, err=%v; want 37", got.String(), err)
	}
	if opens != 1 {
		t.Fatalf("source reopened during retry: %d, want 1", opens)
	}
	if callbackCalls != 2 {
		t.Fatalf("callback calls = %d, want 2", callbackCalls)
	}
	if closes != 0 {
		t.Fatalf("source closed before EOF: %d, want 0", closes)
	}

	// Reading the next index reaches EOF and closes the source exactly once.
	if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF read error = %v, want ErrListIndexOutOfRange", err)
	}
	if closes != 1 {
		t.Fatalf("source close count at EOF = %d, want exactly 1", closes)
	}
	if callbackCalls != 2 {
		t.Fatalf("callback reran while probing EOF: calls=%d, want 2", callbackCalls)
	}
	_ = nextCalls // source advancement is represented by the single-row iterator.
}

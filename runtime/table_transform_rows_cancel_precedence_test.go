package runtime

import (
	"context"
	"errors"
	"testing"
)

// P10-886: a callback may cancel its host context and return an ordinary
// error in the same call. Cancellation must win so the row remains retryable.
func TestTableTransformRowsCancellationPrecedesOrdinaryCallbackError(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(886)})
	opens, reads, closes, callbackCalls := 0, 0, 0, 0
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		opens++
		return &p10886TransformRowsSource{row: row, reads: &reads, closes: &closes}, nil
	})
	if err != nil { t.Fatal(err) }

	host, cancel := context.WithCancel(context.Background())
	ordinaryFailure := errors.New("callback failed while canceling")
	callback := FunctionValue(&NativeFunction{
		Name: "CancelThenRetryTransformRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			callbackCalls++
			if callbackCalls == 1 {
				cancel()
				return Value{}, ordinaryFailure
			}
			id, found, fieldErr := args[0].FieldWithContext("id", NewEvaluationContext())
			if fieldErr != nil || !found { return Value{}, errors.Join(fieldErr, ErrTypeMismatch) }
			return id, nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(source), callback}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first demand error = %v, want context.Canceled (not terminal callback error)", err)
	}
	if opens != 1 || reads != 1 || callbackCalls != 1 || closes != 0 {
		t.Fatalf("after canceled callback: opens=%d reads=%d callbacks=%d closes=%d, want 1/1/1/0", opens, reads, callbackCalls, closes)
	}

	got, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || got.String() != "886" {
		t.Fatalf("retry result = %v err=%v, want 886", got, err)
	}
	if opens != 1 || reads != 1 || callbackCalls != 2 || closes != 0 {
		t.Fatalf("after retry: opens=%d reads=%d callbacks=%d closes=%d, want 1/1/2/0", opens, reads, callbackCalls, closes)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("EOF read error = %v, want ErrListIndexOutOfRange", err)
	}
	if closes != 1 { t.Fatalf("source closes=%d, want exactly once", closes) }
}

type p10886TransformRowsSource struct {
	row Value
	reads *int
	closes *int
	done bool
}

func (it *p10886TransformRowsSource) Next(*EvaluationContext) (Value, bool, error) {
	*it.reads++
	if it.done { return Value{}, false, nil }
	it.done = true
	return it.row, true, nil
}

func (it *p10886TransformRowsSource) Close() error {
	*it.closes++
	return nil
}

func (it *p10886TransformRowsSource) tableIteratorCleanupPending() bool { return false }

package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestTableTransformRowsBudgetsCallbackArgumentBeforeInvocation(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "ID", Value: NumberFromInt64(7)})
	if err != nil {
		t.Fatal(err)
	}
	table, err := NewTable(
		[]TableColumn{{Name: "ID", TypeName: "number"}},
		[]Value{row},
	)
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name:       "BudgetedTableTransformRows",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	result, err := tableTransformRows([]Value{TableValue(table), transform}, nil)
	if err != nil {
		t.Fatal(err)
	}

	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, valueBytes-1)
	if _, err := result.ListItem(limited, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited TransformRows error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("callback calls after rejected argument tuple = %d, want 0", calls)
	}

	// A fresh context retries the same pending row. One slot is charged for
	// the callback tuple and another for publishing the generated list item.
	retry := NewEvaluationContextWithLimits(nil, 10, 2*valueBytes)
	item, err := result.ListItem(retry, 0)
	if err != nil {
		t.Fatalf("TransformRows retry: %v", err)
	}
	if item.Kind() != KindRecord {
		t.Fatalf("TransformRows retry kind = %v, want record", item.Kind())
	}
	if calls != 1 {
		t.Fatalf("callback calls after retry = %d, want 1", calls)
	}
	if got := retry.BytesConsumed(); got != 2*valueBytes {
		t.Fatalf("retry bytes consumed = %d, want %d", got, 2*valueBytes)
	}
}

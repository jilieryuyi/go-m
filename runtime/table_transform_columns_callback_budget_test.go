package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestTransformColumnsBudgetsCallbackArgumentBeforeInvocation(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(41)})
	source, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	transform := FunctionValue(&NativeFunction{
		Name: "BudgetedTransformColumn",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	result, err := source.TransformColumnsLazy(
		[]TableColumnTransform{{Column: "amount", Function: transform}},
		Value{},
	)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := result.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	// The iterator first reserves its 64-byte working set. Leave less than
	// one Value slot beyond that reservation so callback admission is denied.
	valueBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 64+valueBytes-1)
	if _, ok, err := iterator.Next(limited); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited Next = (ok=%v, err=%v), want callback byte-budget failure", ok, err)
	}
	if calls != 0 {
		t.Fatalf("callback calls after rejected argument tuple = %d, want 0", calls)
	}

	got, ok, err := iterator.Next(NewEvaluationContextWithLimits(nil, 10, 1024))
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%v, err=%v), want row", ok, err)
	}
	value, found, err := got.FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || value.String() != "41" {
		t.Fatalf("retry value = %v found=%v err=%v, want 41", value, found, err)
	}
	if calls != 1 {
		t.Fatalf("callback calls after retry = %d, want 1", calls)
	}
}

func TestTransformColumnsReservesOperationWorkspaceBeforeSnapshot(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	operations := ListValue(ListValue(TextValue("amount"), identity))
	context := NewEvaluationContextWithLimits(nil, 10, 135)
	_, err = tableTransformColumns([]Value{TableValue(table), operations}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumns error = %v, want operation-workspace budget error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 before operation snapshot admission", got)
	}
}

func TestTransformColumnsReservesNestedPairBeforeMaterialization(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "amount", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "amount"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	operations := ListValue(ListValue(TextValue("amount"), identity))
	context := NewEvaluationContextWithLimits(nil, 10, 199)
	_, err = tableTransformColumns([]Value{TableValue(table), operations}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumns error = %v, want nested-pair budget error", err)
	}
	if got := context.BytesConsumed(); got != 136 {
		t.Fatalf("bytes consumed = %d, want outer operation reservation 136", got)
	}
}

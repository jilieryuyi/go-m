package runtime

import (
	"errors"
	"testing"
	"unsafe"
)

func TestTransformColumnNamesBudgetsNameGeneratorArguments(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	generator := FunctionValue(&NativeFunction{
		Name: "BudgetedNameGenerator",
		Parameters: []NativeParameter{{Name: "name"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	valueBytes := int64(unsafe.Sizeof(Value{}))
	_, err = tableTransformColumnNames(
		[]Value{TableValue(table), generator},
		NewEvaluationContextWithLimits(nil, 10, 160+valueBytes-1),
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnNames error = %v, want byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("name generator calls = %d, want 0", calls)
	}
}

func TestTransformColumnNamesBudgetsComparerArguments(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "left", Value: NumberFromInt64(1)},
		RecordField{Name: "right", Value: NumberFromInt64(2)},
	)
	table, err := NewTable([]TableColumn{{Name: "left"}, {Name: "right"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	generatorCalls, comparerCalls := 0, 0
	generator := FunctionValue(&NativeFunction{
		Name: "BudgetedNameGenerator",
		Parameters: []NativeParameter{{Name: "name"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			generatorCalls++
			return args[0], nil
		},
	})
	comparer := FunctionValue(&NativeFunction{
		Name: "BudgetedNameComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			comparerCalls++
			return NumberFromInt64(1), nil
		},
	})
	options, err := RecordValue(RecordField{Name: "Comparer", Value: comparer})
	if err != nil {
		t.Fatal(err)
	}
	valueBytes := int64(unsafe.Sizeof(Value{}))
	_, err = tableTransformColumnNames(
		[]Value{TableValue(table), generator, options},
		NewEvaluationContextWithLimits(nil, 10, 320+4*valueBytes-1),
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnNames comparer error = %v, want byte-limit error", err)
	}
	if generatorCalls != 2 {
		t.Fatalf("name generator calls = %d, want 2", generatorCalls)
	}
	if comparerCalls != 0 {
		t.Fatalf("comparer calls = %d, want 0", comparerCalls)
	}
}

func TestTransformColumnNamesReservesWorkspaceBeforeCallingGenerator(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	calls := 0
	generator := FunctionValue(&NativeFunction{
		Name: "MustNotRunBeforeWorkspaceReservation",
		Parameters: []NativeParameter{{Name: "name"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	_, err = tableTransformColumnNames(
		[]Value{TableValue(table), generator},
		NewEvaluationContextWithLimits(nil, 10, 159),
	)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnNames error = %v, want workspace byte-limit error", err)
	}
	if calls != 0 {
		t.Fatalf("name generator calls = %d, want 0 before workspace admission", calls)
	}
}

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

func TestTransformColumnNamesRollsBackPlanWorkspaceOnCallbackFailure(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }
	generator := FunctionValue(&NativeFunction{
		Name: "FailingNameGenerator",
		Parameters: []NativeParameter{{Name: "name"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return Value{}, errors.New("generator failed")
		},
	})
	// Callback invocation work is charged to the caller's context even
	// when the callback fails. Measure that independent charge so this test
	// checks only that the staged TransformColumnNames workspace is refunded.
	callbackContext := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	if _, err := invokeMFunctionWithBudgetedArg(generator, TextValue("id"), callbackContext, "TransformColumnNames baseline failing generator"); err == nil {
		t.Fatal("expected baseline name generator failure")
	}
	callbackBytes := callbackContext.BytesConsumed()

	ctx := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	if _, err := tableTransformColumnNames([]Value{TableValue(table), generator}, ctx); err == nil {
		t.Fatal("expected name generator failure")
	}
	if got := ctx.BytesConsumed(); got != callbackBytes {
		t.Fatalf("bytes after callback failure = %d, want callback charge %d after releasing staged plan workspace", got, callbackBytes)
	}
}

func TestTransformColumnNamesRetainsPlanWorkspaceOnlyAfterPublication(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil { t.Fatal(err) }
	generator := FunctionValue(&NativeFunction{
		Name: "IdentityNameGenerator",
		Parameters: []NativeParameter{{Name: "name"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) { return args[0], nil },
	})
	// Measure the generator's own invocation charge separately. The callback
	// runs in the caller's EvaluationContext, but that cost is not retained by
	// the TransformColumnNames plan workspace being tested below.
	callbackContext := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	if _, err := invokeMFunctionWithBudgetedArg(generator, TextValue("id"), callbackContext, "TransformColumnNames baseline generator"); err != nil {
		t.Fatal(err)
	}
	callbackBytes := callbackContext.BytesConsumed()

	ctx := NewEvaluationContextWithLimits(nil, 10, 1<<20)
	if _, err := tableTransformColumnNames([]Value{TableValue(table), generator}, ctx); err != nil {
		t.Fatal(err)
	}
	// One column retains 160 bytes of plan workspace, 96 bytes of lineage
	// workspace, and 48 bytes for the output schema, in addition to the
	// generator's independently measured callback invocation charge.
	const planBytes int64 = 160 + 96 + 48
	if got, want := ctx.BytesConsumed(), callbackBytes+planBytes; got != want {
		t.Fatalf("retained bytes = %d, want callback charge %d + plan workspace %d = %d", got, callbackBytes, planBytes, want)
	}
}

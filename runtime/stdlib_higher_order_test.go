package runtime

import (
	"errors"
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryListGenerateAndTransformMany(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Generate(() => 0, each _ < 5, each _ + 1)`, `{0, 1, 2, 3, 4}`},
		{`List.Generate(() => 1, each _ <= 3, each _ + 1, each _ * 10)`, `{10, 20, 30}`},
		{`List.Generate(() => 7, each false, each _ + 1)`, `{}`},
		{`List.TransformMany({1, 2}, each {_, _ + 10}, (x, y) => x + y)`, `{2, 12, 4, 14}`},
		{`List.TransformMany({1, 2}, each {}, (x, y) => x + y)`, `{}`},
		{`Text.Repeat("ab", 3)`, `"ababab"`},
		{`Text.Repeat("x", 0)`, `""`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		got := value.String()
		if value.Kind() == KindList {
			items, err := value.ListWithContext(NewEvaluationContext())
			if err != nil { t.Fatalf("%s: materialize result: %v", test.source, err) }
			got = ListValue(items...).String()
		}
		if got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}

func TestStandardLibraryGenerateAndTransformManyRejectInvalidResults(t *testing.T) {
	for _, source := range []string{
		`List.First(List.Generate(() => 0, each 1, each _ + 1))`,
		`List.First(List.TransformMany({1}, each 2, (x, y) => x + y))`,
		`List.First(List.TransformMany({1}, each {1}, (x, y) => missing))`,
		`Text.Repeat("x", -1)`,
		`Text.Repeat("x", 1.5)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}


func TestTransformManyResumesInnerItemAfterResultBudgetFailure(t *testing.T) {
	// These cases target row-budget retry checkpoints; keep the byte budget
	// comfortably above callback tuple reservations so it cannot preempt them.
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	collection := &NativeFunction{
		Name:       "Collection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			// Return an already-materialized collection so this regression
			// isolates result-callback row-budget failure rather than lazy
			// collection-element thunk evaluation.
			return ListValue(NumberFromInt64(10), NumberFromInt64(20)), nil
		},
	}
	retry := &NativeFunction{
		Name:       "Retry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, err
			}
			return arguments[0], nil
		},
	}
	if err := env.Define("Collection", FunctionValue(collection)); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("Retry", FunctionValue(retry)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.TransformMany({1}, each Collection(_), (x, y) => Retry(y))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	limited := NewEvaluationContextWithLimits(nil, 1, 8192)
	first, err := value.ListItem(limited, 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("first TransformMany item = %s, err=%v; want 10", first.String(), err)
	}
	if _, err := value.ListItem(limited, 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second item error = %v, want row budget failure", err)
	}

	healthy := NewEvaluationContextWithLimits(nil, 10, 8192)
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "20" {
		t.Fatalf("retried second TransformMany item = %s, err=%v; want 20", second.String(), err)
	}
}

func TestTransformManyResumesOuterItemAfterCollectionBudgetFailure(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	collection := &NativeFunction{
		Name: "Collection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			if err := ctx.consumeRows(2); err != nil {
				return Value{}, err
			}
			return ListValue(NumberFromInt64(10), NumberFromInt64(20)), nil
		},
	}
	if err := env.Define("Collection", FunctionValue(collection)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.TransformMany({1}, each Collection(_), (x, y) => x + y)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	limited := NewEvaluationContextWithLimits(nil, 1, 8192)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first item error = %v, want row budget failure", err)
	}

	// The collection callback retains its one-argument tuple charge (384 bytes),
	// and the result callback needs a two-argument tuple (768 bytes).
	healthy := NewEvaluationContextWithLimits(nil, 10, 8192)
	first, err := value.ListItem(healthy, 0)
	if err != nil || first.String() != "11" {
		t.Fatalf("retried first TransformMany item = %s, err=%v; want 11", first.String(), err)
	}
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "21" {
		t.Fatalf("second TransformMany item = %s, err=%v; want 21", second.String(), err)
	}
}

func TestNestedTransformManyTransformResumesPendingInputAfterBudgetFailure(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	retry := &NativeFunction{
		Name: "Retry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, err
			}
			return arguments[0], nil
		},
	}
	if err := env.Define("Retry", FunctionValue(retry)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Transform(List.TransformMany({1}, each {10, 20}, (x, y) => y), each Retry(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	// Each outer Transform output and Retry callback consumes one row; allow
	// the first item to finish, then exhaust the budget inside the second callback.
	limited := NewEvaluationContextWithLimits(nil, 3, 8192)
	first, err := value.ListItem(limited, 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("first nested item = %s, err=%v; want 10", first.String(), err)
	}
	if _, err := value.ListItem(limited, 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second nested item error = %v, want row budget failure", err)
	}

	healthy := NewEvaluationContextWithLimits(nil, 10, 8192)
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "20" {
		t.Fatalf("retried nested item = %s, err=%v; want 20", second.String(), err)
	}
}

func TestListGenerateSelectorRetryDoesNotAdvanceStateTwice(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	retry := &NativeFunction{
		Name: "Retry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, err
			}
			return arguments[0], nil
		},
	}
	if err := env.Define("Retry", FunctionValue(retry)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Generate(() => 1, each _ <= 2, each _ + 1, each Retry(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	limited := NewEvaluationContextWithLimits(nil, 1, 4096)
	first, err := value.ListItem(limited, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("first generated item = %s, err=%v; want 1", first.String(), err)
	}
	if _, err := value.ListItem(limited, 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second generated item error = %v, want row budget failure", err)
	}

	healthy := NewEvaluationContextWithLimits(nil, 10, 4096)
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("retried generated item = %s, err=%v; want 2", second.String(), err)
	}
	if _, err := value.ListItem(healthy, 2); err != ErrListIndexOutOfRange {
		t.Fatalf("third generated item error = %v, want end of list", err)
	}
}


func TestNestedTransformManyResumesAcrossBothAdapters(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	retry := &NativeFunction{
		Name: "Retry",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, err
			}
			return arguments[0], nil
		},
	}
	if err := env.Define("Retry", FunctionValue(retry)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.TransformMany(List.TransformMany({1}, each {10, 20}, (x, y) => y), each {_, _ + 100}, (x, y) => Retry(y))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	limited := NewEvaluationContextWithLimits(nil, 1, 8192)
	first, err := value.ListItem(limited, 0)
	if err != nil || first.String() != "10" {
		t.Fatalf("first nested TransformMany item = %s, err=%v; want 10", first.String(), err)
	}
	if _, err := value.ListItem(limited, 1); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("second nested TransformMany item error = %v, want row budget failure", err)
	}

	healthy := NewEvaluationContextWithLimits(nil, 10, 8192)
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "110" {
		t.Fatalf("retried nested TransformMany item = %s, err=%v; want 110", second.String(), err)
	}
	third, err := value.ListItem(healthy, 2)
	if err != nil || third.String() != "20" {
		t.Fatalf("third nested TransformMany item = %s, err=%v; want 20", third.String(), err)
	}
}

func TestListGenerateRetriesEveryCallbackPhaseWithoutDoubleAdvance(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	calls := map[string]int{}
	failNext := map[string]bool{
		"Initial":  true,
		"Condition": true,
		"Next":     true,
		"Selector": true,
	}
	register := func(name string, parameters []NativeParameter, fn func([]Value) (Value, error)) {
		t.Helper()
		native := &NativeFunction{
			Name:       name,
			Parameters: parameters,
			Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
				calls[name]++
				if failNext[name] {
					failNext[name] = false
					return Value{}, ErrEvaluationRowLimit
				}
				return fn(arguments)
			},
		}
		if err := env.Define(name, FunctionValue(native)); err != nil {
			t.Fatal(err)
		}
	}
	register("Initial", nil, func([]Value) (Value, error) {
		return NumberFromInt64(0), nil
	})
	register("Condition", []NativeParameter{{Name: "state"}}, func(arguments []Value) (Value, error) {
		number, _ := arguments[0].Number()
		return LogicalValue(number.Cmp(new(big.Rat).SetInt64(2)) < 0), nil
	})
	register("Next", []NativeParameter{{Name: "state"}}, func(arguments []Value) (Value, error) {
		number, _ := arguments[0].Number()
		return NumberValue(new(big.Rat).Add(number, new(big.Rat).SetInt64(1))), nil
	})
	register("Selector", []NativeParameter{{Name: "state"}}, func(arguments []Value) (Value, error) {
		return arguments[0], nil
	})

	program, diagnostics := parser.Parse(`List.Generate(() => Initial(), each Condition(_), each Next(_), each Selector(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}

	readAfterTransientFailures := func(index int64, want string, failures int) {
		t.Helper()
		for attempt := 0; attempt < failures; attempt++ {
			_, readErr := value.ListItem(NewEvaluationContext(), index)
			if !errors.Is(readErr, ErrEvaluationRowLimit) {
				t.Fatalf("item %d attempt %d error = %v, want transient callback failure", index, attempt+1, readErr)
			}
		}
		got, readErr := value.ListItem(NewEvaluationContext(), index)
		if readErr != nil || got.String() != want {
			t.Fatalf("item %d = %s, err=%v; want %s", index, got.String(), readErr, want)
		}
	}

	// The first output retries Initial, Condition, and Selector independently.
	readAfterTransientFailures(0, "0", 3)
	if calls["Initial"] != 2 || calls["Condition"] != 2 || calls["Selector"] != 2 || calls["Next"] != 0 {
		t.Fatalf("first item callback counts = %#v; want initial=2 condition=2 selector=2 next=0", calls)
	}

	// The second output retries Next without re-running the completed first
	// output's initial-state, condition, or selector callbacks.
	readAfterTransientFailures(1, "1", 1)
	if calls["Initial"] != 2 || calls["Next"] != 2 || calls["Condition"] != 3 || calls["Selector"] != 3 {
		t.Fatalf("second item callback counts = %#v; want initial=2 next=2 condition=3 selector=3", calls)
	}
}

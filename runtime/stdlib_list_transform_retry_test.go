package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListTransformDynamicSourceIsLazyAndRetriesPendingItem(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}

	attempts := 0
	seen := make([]string, 0, 3)
	transform := &NativeFunction{
		Name:       "RetryTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
			attempts++
			if attempts == 1 {
				if err := ctx.consumeRows(2); err != nil {
					return Value{}, err
				}
			}
			value := arguments[0].String()
			seen = append(seen, value)
			if err := ctx.consumeRows(1); err != nil {
				return Value{}, err
			}
			return arguments[0], nil
		},
	}
	if err := env.Define("RetryTransform", FunctionValue(transform)); err != nil {
		t.Fatal(err)
	}

	program, diagnostics := parser.Parse(`List.Transform(List.Generate(() => 1, each _ <= 2, each _ + 1), each RetryTransform(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if attempts != 0 {
		t.Fatalf("transform ran during construction: attempts=%d, want 0", attempts)
	}

	limited := NewEvaluationContextWithLimits(nil, 1, 1024)
	if _, err := value.ListItem(limited, 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first item error = %v, want row budget failure", err)
	}

	healthy := NewEvaluationContextWithLimits(nil, 10, 1024)
	first, err := value.ListItem(healthy, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("retried first item = %s, err=%v; want 1", first.String(), err)
	}
	second, err := value.ListItem(healthy, 1)
	if err != nil || second.String() != "2" {
		t.Fatalf("second item = %s, err=%v; want 2", second.String(), err)
	}
	if _, err := value.ListItem(healthy, 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("third item error = %v, want end of list", err)
	}
	if attempts != 3 {
		t.Fatalf("transform attempts = %d, want 3 (one failed, then two successful)", attempts)
	}
	if len(seen) != 2 || seen[0] != "1" || seen[1] != "2" {
		t.Fatalf("transformed source values = %#v, want [1 2]", seen)
	}
}

func TestListTransformDynamicSourceDoesNotRunForEmptyInput(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	calls := 0
	transform := &NativeFunction{
		Name:       "CountTransform",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return arguments[0], nil
		},
	}
	if err := env.Define("CountTransform", FunctionValue(transform)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Transform(List.Generate(() => 1, each false, each _ + 1), each CountTransform(_))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if calls != 0 {
		t.Fatalf("transform ran during construction: calls=%d, want 0", calls)
	}
	if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("first item error = %v, want empty-list EOF", err)
	}
	if calls != 0 {
		t.Fatalf("transform ran for empty source: calls=%d, want 0", calls)
	}
}

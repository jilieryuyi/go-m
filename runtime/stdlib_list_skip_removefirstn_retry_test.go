package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListPredicatePrefixRemovalResumesAfterSuccessfulPredicateCancellation(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(functionName, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()

			calls := 0
			predicate := &NativeFunction{
				Name:       "CancelOncePredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
					calls++
					value, ok := arguments[0].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					if calls == 1 {
						cancel()
					}
					return LogicalValue(value.Num().Int64() < 3), nil
				},
			}

			source := functionName + "(source, each CancelOncePredicate(_))"
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3))); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("CancelOncePredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}

			value, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", functionName, err)
			}
			if calls != 0 {
				t.Fatalf("%s evaluated predicate eagerly: calls=%d", functionName, calls)
			}

			if _, err := value.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("first item error = %v, want context cancellation", err)
			}
			if calls != 1 {
				t.Fatalf("predicate calls after cancellation = %d, want 1", calls)
			}

			retry := NewEvaluationContextWithContext(context.Background())
			first, err := value.ListItem(retry, 0)
			if err != nil || first.String() != "3" {
				t.Fatalf("retried first item = %s, err=%v; want 3", first.String(), err)
			}
			if calls != 3 {
				t.Fatalf("predicate calls after retry = %d, want 3; completed predicate must not repeat", calls)
			}
			if _, err := value.ListItem(retry, 1); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("item after retained suffix = %v, want EOF", err)
			}
			if calls != 3 {
				t.Fatalf("predicate calls after EOF = %d, want 3", calls)
			}
		})
	}
}

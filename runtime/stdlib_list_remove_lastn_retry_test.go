package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListRemoveLastNConditionResumesAfterSuccessfulPredicateCancellation(t *testing.T) {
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
			return LogicalValue(value.Num().Int64() >= 2), nil
		},
	}

	program, diagnostics := parser.Parse("List.RemoveLastN(source, each CancelOncePredicate(_))")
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
		t.Fatalf("construct RemoveLastN: %v", err)
	}
	if calls != 0 {
		t.Fatalf("RemoveLastN evaluated eagerly: predicate calls=%d", calls)
	}

	canceled := NewEvaluationContextWithContext(host)
	if _, err := value.ListItem(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first item error = %v, want context cancellation", err)
	}
	if calls != 1 {
		t.Fatalf("predicate calls after cancellation = %d, want 1", calls)
	}

	retry := NewEvaluationContextWithContext(context.Background())
	first, err := value.ListItem(retry, 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("retried first item = %s, err=%v; want 1", first.String(), err)
	}
	if calls != 3 {
		t.Fatalf("predicate calls after retry = %d, want 3; completed suffix predicate must not repeat", calls)
	}
	if _, err := value.ListItem(retry, 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after retained prefix = %v, want EOF", err)
	}
	if calls != 3 {
		t.Fatalf("predicate calls after EOF = %d, want 3", calls)
	}
}

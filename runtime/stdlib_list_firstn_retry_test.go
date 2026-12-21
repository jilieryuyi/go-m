package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListFirstNConditionRetriesPendingItemAndStopsAtFirstFalse(t *testing.T) {
	sourceCalls := 0
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		sourceCalls++
		switch index {
		case 0:
			return NumberFromInt64(1), true, nil
		case 1:
			return NumberFromInt64(2), true, nil
		default:
			return Value{}, false, nil
		}
	}

	predicateCalls := 0
	predicate := &NativeFunction{
		Name:       "RetryPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			predicateCalls++
			if predicateCalls == 1 {
				return Value{}, ErrEvaluationRowLimit
			}
			value, _ := arguments[0].Number()
			return LogicalValue(value.Num().Int64() == 1), nil
		},
	}

	program, diagnostics := parser.Parse("List.FirstN(source, each RetryPredicate(_))")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("RetryPredicate", FunctionValue(predicate)); err != nil {
		t.Fatal(err)
	}
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("construct FirstN: %v", err)
	}
	if sourceCalls != 0 || predicateCalls != 0 {
		t.Fatalf("FirstN was eager: source calls=%d predicate calls=%d", sourceCalls, predicateCalls)
	}

	if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("first predicate attempt = %v, want row limit", err)
	}
	first, err := result.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("retried first item = %s, err=%v; want 1", first.String(), err)
	}
	if _, err := result.ListItem(NewEvaluationContext(), 1); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after false predicate = %v, want EOF", err)
	}
	if sourceCalls != 2 {
		t.Fatalf("source calls = %d, want 2; FirstN must stop at the first false predicate", sourceCalls)
	}
	if predicateCalls != 3 {
		t.Fatalf("predicate calls = %d, want 3 (one transient failure, then true and false)", predicateCalls)
	}
}

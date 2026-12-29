package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListPredicateRemovalCachesPermanentPredicateErrors(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN", "List.RemoveLastN"} {
		t.Run(functionName, func(t *testing.T) {
			calls := 0
			permanent := errors.New("permanent predicate failure")
			predicate := &NativeFunction{
				Name:       "FailingPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					calls++
					return Value{}, permanent
				},
			}

			source := functionName + "(source, each FailingPredicate(_))"
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2))); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("FailingPredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", functionName, err)
			}

			for attempt := 0; attempt < 2; attempt++ {
				_, got := value.ListItem(NewEvaluationContext(), 0)
				if !errors.Is(got, permanent) {
					t.Fatalf("attempt %d error = %v, want permanent predicate failure", attempt+1, got)
				}
			}
			if calls != 1 {
				t.Fatalf("predicate invoked %d times after repeated permanent failure, want exactly once", calls)
			}
		})
	}
}


func TestListPredicateRemovalCachesInvalidPredicateResults(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN", "List.RemoveLastN"} {
		t.Run(functionName, func(t *testing.T) {
			calls := 0
			predicate := &NativeFunction{
				Name:       "InvalidPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					calls++
					return NumberFromInt64(1), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(source, each InvalidPredicate(_))")
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2))); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("InvalidPredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", functionName, err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				_, got := value.ListItem(NewEvaluationContext(), 0)
				if !errors.Is(got, ErrTypeMismatch) {
					t.Fatalf("attempt %d error = %v, want ErrTypeMismatch", attempt+1, got)
				}
			}
			if calls != 1 {
				t.Fatalf("predicate invoked %d times after invalid result, want exactly once", calls)
			}
		})
	}
}


func TestListPredicateRemovalCachesPermanentDynamicSourceErrors(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN", "List.RemoveLastN"} {
		t.Run(functionName, func(t *testing.T) {
			failure := errors.New("permanent dynamic source failure")
			sourceCalls := 0
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				sourceCalls++
				return Value{}, false, failure
			}
			predicate := &NativeFunction{
				Name:       "NeverReachedPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					t.Fatal("predicate must not run after source failure")
					return LogicalValue(true), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(source, each NeverReachedPredicate(_))")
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
			if err := env.Define("NeverReachedPredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", functionName, err)
			}
			for attempt := 0; attempt < 2; attempt++ {
				_, got := value.ListItem(NewEvaluationContext(), 0)
				if !errors.Is(got, failure) {
					t.Fatalf("attempt %d error = %v, want dynamic source failure", attempt+1, got)
				}
			}
			if sourceCalls != 1 {
				t.Fatalf("dynamic source invoked %d times after permanent failure, want exactly once", sourceCalls)
			}
		})
	}
}

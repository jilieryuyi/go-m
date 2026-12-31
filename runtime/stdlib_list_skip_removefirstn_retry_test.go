package runtime

import (
	"context"
	"errors"
	"sync"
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


func TestListPrefixPredicateAdaptersConcurrentConsumersShareProgress(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(functionName, func(t *testing.T) {
			var mu sync.Mutex
			predicateCalls := 0
			predicate := &NativeFunction{
				Name:       "ConcurrentPrefixPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
					mu.Lock()
					predicateCalls++
					mu.Unlock()
					value, ok := arguments[0].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return LogicalValue(value.Num().Int64() < 3), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(source, each ConcurrentPrefixPredicate(_))")
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4))); err != nil {
				t.Fatal(err)
			}
			if err := env.Define("ConcurrentPrefixPredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct %s: %v", functionName, err)
			}

			var wg sync.WaitGroup
			values := make([]string, 2)
			errs := make([]error, 2)
			for index := range values {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					item, itemErr := result.ListItem(NewEvaluationContext(), int64(index))
					if itemErr != nil {
						errs[index] = itemErr
						return
					}
					values[index] = item.String()
				}(index)
			}
			wg.Wait()
			for index, want := range []string{"3", "4"} {
				if errs[index] != nil {
					t.Fatalf("consumer %d: %v", index, errs[index])
				}
				if values[index] != want {
					t.Fatalf("consumer %d = %s, want %s", index, values[index], want)
				}
			}
			mu.Lock()
			gotCalls := predicateCalls
			mu.Unlock()
			if gotCalls != 3 {
				t.Fatalf("predicate calls = %d, want 3 (two skipped items and first retained item)", gotCalls)
			}
			if _, err := result.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("item after retained suffix = %v, want EOF", err)
			}
		})
	}
}


func TestNestedListPrefixPredicateResumesAfterSourceCancellation(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(functionName, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			var sourceCalls int
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				sourceCalls++
				if index >= 4 {
					return Value{}, false, nil
				}
				if sourceCalls == 1 {
					cancel()
				}
				return NumberFromInt64(index + 1), true, nil
			}
			predicateCalls := 0
			predicate := &NativeFunction{
				Name:       "NestedPrefixPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
					predicateCalls++
					value, ok := arguments[0].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					return LogicalValue(value.Num().Int64() < 3), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(List.FirstN(source, 4), each NestedPrefixPredicate(_))")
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
			if err := env.Define("NestedPrefixPredicate", FunctionValue(predicate)); err != nil {
				t.Fatal(err)
			}
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil {
				t.Fatalf("construct nested %s: %v", functionName, err)
			}
			if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("first read error = %v, want context.Canceled", err)
			}
			if predicateCalls != 0 {
				t.Fatalf("predicate ran before nested source recovered: %d calls", predicateCalls)
			}
			first, err := result.ListItem(NewEvaluationContext(), 0)
			if err != nil || first.String() != "3" {
				t.Fatalf("retried first item = %s, err=%v; want 3", first.String(), err)
			}
			if predicateCalls != 3 {
				t.Fatalf("predicate calls = %d, want 3", predicateCalls)
			}
			if sourceCalls != 4 {
				t.Fatalf("source calls = %d, want 4 (one canceled attempt plus three published values)", sourceCalls)
			}
		})
	}
}

func TestListCountSkipClosesSourceAtEarlyEOF(t *testing.T) {
	for _, operation := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(operation, func(t *testing.T) {
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(11), true, nil }
				return Value{}, false, nil
			}
			result, err := listSkipCountView(Value{kind: KindList, listGenerator: source}, 3, NewEvaluationContext(), operation)
			if err != nil { t.Fatal(err) }
			if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("first output = %v, want EOF after source exhausted during skip", err)
			}
			if source.next != nil { t.Fatal("skip adapter retained source producer after early EOF") }
			if result.listGenerator.next != nil { t.Fatal("skip adapter retained producer after early EOF") }
		})
	}
}

func TestListCountSkipReleasesSourceAfterPermanentFailure(t *testing.T) {
	for _, operation := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(operation, func(t *testing.T) {
			permanent := errors.New("permanent skip source failure")
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				return Value{}, false, permanent
			}
			result, err := listSkipCountView(Value{kind: KindList, listGenerator: source}, 2, NewEvaluationContext(), operation)
			if err != nil { t.Fatal(err) }
			for attempt := 0; attempt < 2; attempt++ {
				_, readErr := result.ListItem(NewEvaluationContext(), 0)
				if !errors.Is(readErr, permanent) { t.Fatalf("attempt %d error = %v, want permanent source failure", attempt+1, readErr) }
			}
			if source.next != nil { t.Fatal("skip adapter retained source producer after permanent failure") }
			if result.listGenerator.next != nil { t.Fatal("skip adapter retained producer after permanent failure") }
		})
	}
}

func TestListPredicateSkipClosesSourceAtEOFAndPermanentFailure(t *testing.T) {
	for _, operation := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(operation+"/early-eof", func(t *testing.T) {
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
				if index == 0 { return NumberFromInt64(1), true, nil }
				return Value{}, false, nil
			}
			predicate := stdlibFunction("test.skip", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
				return LogicalValue(true), nil
			})
			result, err := listSkipCondition(Value{kind: KindList, listGenerator: source}, FunctionValue(predicate), NewEvaluationContext(), operation)
			if err != nil { t.Fatal(err) }
			if _, err := result.ListItem(NewEvaluationContext(), 0); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("first output = %v, want EOF after all source items were skipped", err)
			}
			if source.next != nil { t.Fatal("predicate skip retained source producer after EOF") }
			if result.listGenerator.next != nil { t.Fatal("predicate skip retained adapter producer after EOF") }
		})

		t.Run(operation+"/permanent-error", func(t *testing.T) {
			permanent := errors.New("permanent predicate skip source failure")
			source := &listGeneratorData{}
			source.next = func(_ *EvaluationContext, _ int64) (Value, bool, error) {
				return Value{}, false, permanent
			}
			predicateCalls := 0
			predicate := stdlibFunction("test.skip", []string{"item"}, nil, func([]Value, *EvaluationContext) (Value, error) {
				predicateCalls++
				return LogicalValue(true), nil
			})
			result, err := listSkipCondition(Value{kind: KindList, listGenerator: source}, FunctionValue(predicate), NewEvaluationContext(), operation)
			if err != nil { t.Fatal(err) }
			for attempt := 0; attempt < 2; attempt++ {
				_, readErr := result.ListItem(NewEvaluationContext(), 0)
				if !errors.Is(readErr, permanent) { t.Fatalf("attempt %d error = %v, want permanent source failure", attempt+1, readErr) }
			}
			if predicateCalls != 0 { t.Fatalf("predicate calls = %d, want 0", predicateCalls) }
			if source.next != nil { t.Fatal("predicate skip retained source producer after permanent failure") }
			if result.listGenerator.next != nil { t.Fatal("predicate skip retained adapter producer after permanent failure") }
		})
	}
}

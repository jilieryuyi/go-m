package runtime

import (
	"context"
	"errors"
	"testing"
	"sync"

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


func TestListRemoveLastNConditionPermanentPredicateErrorIsTerminal(t *testing.T) {
	failure := errors.New("permanent suffix predicate failure")
	calls := 0
	predicate := &NativeFunction{
		Name:       "FailingSuffixPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			calls++
			return Value{}, failure
		},
	}
	program, diagnostics := parser.Parse("List.RemoveLastN(source, each FailingSuffixPredicate(_))")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2))); err != nil { t.Fatal(err) }
	if err := env.Define("FailingSuffixPredicate", FunctionValue(predicate)); err != nil { t.Fatal(err) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("construct RemoveLastN: %v", err) }

	for attempt := 0; attempt < 2; attempt++ {
		if _, err := value.ListItem(NewEvaluationContext(), 0); !errors.Is(err, failure) {
			t.Fatalf("attempt %d error = %v, want permanent predicate error", attempt+1, err)
		}
	}
	if calls != 1 { t.Fatalf("predicate calls = %d, want 1 after terminal failure", calls) }
}

func TestListRemoveLastNConditionConcurrentConsumersShareSuffixScan(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	predicate := &NativeFunction{
		Name:       "CountSuffixPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			mu.Lock()
			calls++
			mu.Unlock()
			value, ok := arguments[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(value.Num().Int64() > 2), nil
		},
	}
	program, diagnostics := parser.Parse("List.RemoveLastN(source, each CountSuffixPredicate(_))")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4))); err != nil { t.Fatal(err) }
	if err := env.Define("CountSuffixPredicate", FunctionValue(predicate)); err != nil { t.Fatal(err) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("construct RemoveLastN: %v", err) }

	var wg sync.WaitGroup
	values := make([]string, 2)
	errs := make([]error, 2)
	for index := range values {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			item, itemErr := result.ListItem(NewEvaluationContext(), int64(index))
			if itemErr != nil { errs[index] = itemErr; return }
			values[index] = item.String()
		}(index)
	}
	wg.Wait()
	for index, want := range []string{"1", "2"} {
		if errs[index] != nil { t.Fatalf("consumer %d: %v", index, errs[index]) }
		if values[index] != want { t.Fatalf("consumer %d = %s, want %s", index, values[index], want) }
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 3 { t.Fatalf("suffix predicate calls = %d, want exactly 3", gotCalls) }
	if _, err := result.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
		t.Fatalf("item after retained prefix = %v, want EOF", err)
	}
	mu.Lock()
	gotCalls = calls
	mu.Unlock()
	if gotCalls != 3 { t.Fatalf("predicate calls after EOF = %d, want 3", gotCalls) }
}


func TestListRemoveLastNConditionRetriesAfterSourceMaterializationCancellation(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelOnce := true
	source := &listGeneratorData{}
	source.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
		if index >= 3 { return Value{}, false, nil }
		if cancelOnce {
			cancelOnce = false
			cancel()
		}
		return NumberFromInt64(index + 1), true, nil
	}
	predicateCalls := 0
	predicate := &NativeFunction{
		Name:       "SourceCancelSuffixPredicate",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			predicateCalls++
			value, ok := arguments[0].Number()
			if !ok { return Value{}, ErrTypeMismatch }
			return LogicalValue(value.Num().Int64() > 1), nil
		},
	}
	program, diagnostics := parser.Parse("List.RemoveLastN(source, each SourceCancelSuffixPredicate(_))")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", Value{kind: KindList, listGenerator: source}); err != nil { t.Fatal(err) }
	if err := env.Define("SourceCancelSuffixPredicate", FunctionValue(predicate)); err != nil { t.Fatal(err) }
	result, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatalf("construct RemoveLastN: %v", err) }

	if _, err := result.ListItem(NewEvaluationContextWithContext(host), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first item error = %v, want source cancellation", err)
	}
	if predicateCalls != 0 { t.Fatalf("predicate ran before source completed: %d calls", predicateCalls) }

	first, err := result.ListItem(NewEvaluationContextWithContext(context.Background()), 0)
	if err != nil || first.String() != "1" {
		t.Fatalf("retried first item = %s, err=%v; want 1", first.String(), err)
	}
	if predicateCalls != 3 { t.Fatalf("predicate calls after retry = %d, want 3", predicateCalls) }
}

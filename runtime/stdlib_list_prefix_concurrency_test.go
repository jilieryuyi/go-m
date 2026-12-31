package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

type signalingListGeneratorLocker struct {
	mu      *sync.Mutex
	waiting chan struct{}
}

func (l *signalingListGeneratorLocker) Lock() { l.mu.Lock() }

func (l *signalingListGeneratorLocker) Unlock() {
	l.mu.Unlock()
	select {
	case l.waiting <- struct{}{}:
	default:
	}
}

func TestPrefixPredicateAdaptersShareConcurrentGeneration(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(functionName, func(t *testing.T) {
			var mu sync.Mutex
			calls := 0
			predicate := &NativeFunction{
				Name:       "CountPrefixPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
					mu.Lock()
					calls++
					mu.Unlock()
					value, ok := arguments[0].Number()
					if !ok { return Value{}, ErrTypeMismatch }
					return LogicalValue(value.Num().Int64() < 3), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(source, each CountPrefixPredicate(_))")
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3), NumberFromInt64(4))); err != nil { t.Fatal(err) }
			if err := env.Define("CountPrefixPredicate", FunctionValue(predicate)); err != nil { t.Fatal(err) }
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil { t.Fatalf("construct %s: %v", functionName, err) }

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
			for index, want := range []string{"3", "4"} {
				if errs[index] != nil { t.Fatalf("consumer %d: %v", index, errs[index]) }
				if values[index] != want { t.Fatalf("consumer %d = %s, want %s", index, values[index], want) }
			}
			mu.Lock()
			gotCalls := calls
			mu.Unlock()
			if gotCalls != 3 { t.Fatalf("predicate calls = %d, want 3 (two skipped items and first retained item)", gotCalls) }
			if _, err := result.ListItem(NewEvaluationContext(), 2); !errors.Is(err, ErrListIndexOutOfRange) {
				t.Fatalf("item after retained suffix = %v, want EOF", err)
			}
			mu.Lock()
			gotCalls = calls
			mu.Unlock()
			if gotCalls != 3 { t.Fatalf("predicate calls after EOF = %d, want 3", gotCalls) }
		})
	}
}

func TestPrefixPredicateAdapterCanceledWaiterDoesNotCancelProducer(t *testing.T) {
	for _, functionName := range []string{"List.Skip", "List.RemoveFirstN"} {
		t.Run(functionName, func(t *testing.T) {
			started := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			calls := 0
			predicate := &NativeFunction{
				Name:       "BlockingPrefixPredicate",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
					calls++
					value, ok := arguments[0].Number()
					if !ok { return Value{}, ErrTypeMismatch }
					if calls == 1 {
						close(started)
						<-release
					}
					return LogicalValue(value.Num().Int64() < 2), nil
				},
			}
			program, diagnostics := parser.Parse(functionName + "(source, each BlockingPrefixPredicate(_))")
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
			if err := env.Define("source", ListValue(NumberFromInt64(1), NumberFromInt64(2))); err != nil { t.Fatal(err) }
			if err := env.Define("BlockingPrefixPredicate", FunctionValue(predicate)); err != nil { t.Fatal(err) }
			result, err := NewEvaluator().Evaluate(program.Expression, env)
			if err != nil { t.Fatalf("construct %s: %v", functionName, err) }
			if result.listGenerator == nil { t.Fatal("expected generated prefix adapter") }

			waiting := make(chan struct{}, 1)
			result.listGenerator.mu.Lock()
			result.listGenerator.cond = sync.NewCond(&signalingListGeneratorLocker{mu: &result.listGenerator.mu, waiting: waiting})
			result.listGenerator.mu.Unlock()

			type ownerResult struct { value Value; err error }
			ownerDone := make(chan ownerResult, 1)
			go func() {
				value, itemErr := result.ListItem(NewEvaluationContext(), 0)
				ownerDone <- ownerResult{value: value, err: itemErr}
			}()
			<-started

			waitContext, cancelWaiter := context.WithCancel(context.Background())
			waiterDone := make(chan error, 1)
			go func() {
				_, itemErr := result.ListItem(NewEvaluationContextWithContext(waitContext), 0)
				waiterDone <- itemErr
			}()
			<-waiting
			cancelWaiter()
			if err := <-waiterDone; !errors.Is(err, context.Canceled) {
				t.Fatalf("waiting consumer error = %v, want context cancellation", err)
			}
			releaseOnce.Do(func() { close(release) })
			owner := <-ownerDone
			if owner.err != nil || owner.value.String() != "2" {
				t.Fatalf("producer result = %s, err=%v; want 2", owner.value.String(), owner.err)
			}
			if calls != 2 { t.Fatalf("predicate calls = %d, want exactly 2", calls) }
		})
	}
}

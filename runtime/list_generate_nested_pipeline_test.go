package runtime

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateListGenerateSourceWithBindings(t *testing.T, source string, bindings map[string]Value) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	for name, value := range bindings {
		if err := environment.Define(name, value); err != nil {
			t.Fatal(err)
		}
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate %q: %v", source, err)
	}
	return value
}

func TestListGenerateNestedTransformFirstNResumesAfterCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	selectorCalls := 0
	selector := &NativeFunction{
		Name: "CancelProjection",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			selectorCalls++
			cancel()
			number, ok := arguments[0].Number()
			if !ok {
				return Value{}, ErrTypeMismatch
			}
			return NumberValue(number), nil
		},
	}
	value := evaluateListGenerateSourceWithBindings(t,
		`List.FirstN(List.Transform(List.Generate(() => 1, each _ <= 2, each _ + 1, each CancelProjection(_)), each _ + 10), 2)`,
		map[string]Value{"CancelProjection": FunctionValue(selector)},
	)

	canceled := NewEvaluationContextWithLimits(hostContext, 100, 4096)
	if _, err := value.ListItem(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("first nested item error = %v, want context.Canceled", err)
	}
	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != "11" {
		t.Fatalf("retried nested item = %s, err=%v; want 11", first.String(), err)
	}
	second, err := value.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.String() != "12" {
		t.Fatalf("second nested item = %s, err=%v; want 12", second.String(), err)
	}
	if selectorCalls != 2 {
		t.Fatalf("selector calls = %d, want 2; each successful selector must survive nested cancellation", selectorCalls)
	}
}

func TestListGenerateNestedFirstNResumesRowAndByteBudgetFailures(t *testing.T) {
	for _, test := range []struct {
		name string
		limit func(*EvaluationContext) error
		want error
	}{
		{
			name: "row budget",
			limit: func(ctx *EvaluationContext) error { return ctx.consumeRows(2) },
			want: ErrEvaluationRowLimit,
		},
		{
			name: "byte budget",
			limit: func(ctx *EvaluationContext) error { return ctx.consumeBytes(2048) },
			want: ErrEvaluationByteLimit,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			callback := &NativeFunction{
				Name: "BudgetedProjection",
				Parameters: []NativeParameter{{Name: "value"}},
				Contextual: func(arguments []Value, ctx *EvaluationContext) (Value, error) {
					calls++
					if calls == 1 {
						if err := test.limit(ctx); err != nil {
							return Value{}, err
						}
					}
					return arguments[0], nil
				},
			}
			value := evaluateListGenerateSourceWithBindings(t,
				`List.FirstN(List.Transform(List.Generate(() => 3, each true, each _ + 1, each BudgetedProjection(_)), each _ * 2), 1)`,
				map[string]Value{"BudgetedProjection": FunctionValue(callback)},
			)
			limited := NewEvaluationContextWithLimits(nil, 1, 1024)
			_, err := value.ListItem(limited, 0)
			if !errors.Is(err, test.want) {
				t.Fatalf("limited item error = %v, want %v", err, test.want)
			}
			got, err := value.ListItem(NewEvaluationContext(), 0)
			if err != nil || got.String() != "6" {
				t.Fatalf("retried item = %s, err=%v; want 6", got.String(), err)
			}
			if calls != 2 {
				t.Fatalf("projection calls = %d, want 2 (one budget failure, one success)", calls)
			}
		})
	}
}

func TestListGenerateNestedSameIndexConcurrentConsumersShareOneResult(t *testing.T) {
	var mu sync.Mutex
	initialCalls, conditionCalls, selectorCalls := 0, 0, 0
	initial := &NativeFunction{
		Name: "CountInitial",
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			mu.Lock()
			initialCalls++
			mu.Unlock()
			return NumberFromInt64(9), nil
		},
	}
	condition := &NativeFunction{
		Name: "CountCondition",
		Parameters: []NativeParameter{{Name: "state"}},
		Contextual: func(_ []Value, _ *EvaluationContext) (Value, error) {
			mu.Lock()
			conditionCalls++
			mu.Unlock()
			return LogicalValue(true), nil
		},
	}
	next := &NativeFunction{
		Name: "CountNext",
		Parameters: []NativeParameter{{Name: "state"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			return arguments[0], nil
		},
	}
	selector := &NativeFunction{
		Name: "CountSelector",
		Parameters: []NativeParameter{{Name: "state"}},
		Contextual: func(arguments []Value, _ *EvaluationContext) (Value, error) {
			mu.Lock()
			selectorCalls++
			mu.Unlock()
			return arguments[0], nil
		},
	}
	value := evaluateListGenerateSourceWithBindings(t,
		`List.FirstN(List.Transform(List.Generate(CountInitial, each CountCondition(_), each CountNext(_), each CountSelector(_)), each _ + 1), 1)`,
		map[string]Value{
			"CountInitial": FunctionValue(initial),
			"CountCondition": FunctionValue(condition),
			"CountNext": FunctionValue(next),
			"CountSelector": FunctionValue(selector),
		},
	)

	const consumers = 24
	var wait sync.WaitGroup
	values := make([]Value, consumers)
	errs := make([]error, consumers)
	for i := 0; i < consumers; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			values[index], errs[index] = value.ListItem(NewEvaluationContext(), 0)
		}(i)
	}
	wait.Wait()
	for i := range values {
		if errs[i] != nil || values[i].String() != "10" {
			t.Fatalf("consumer %d = %s, err=%v; want 10", i, values[i].String(), errs[i])
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if initialCalls != 1 || conditionCalls != 1 || selectorCalls != 1 {
		t.Fatalf("callback counts initial/condition/selector = %d/%d/%d, want 1/1/1", initialCalls, conditionCalls, selectorCalls)
	}
}

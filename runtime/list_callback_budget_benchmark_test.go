package runtime

import (
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// Benchmarks isolate the budgeted callback boundary from parsing and
// environment construction. ReportAllocs makes unexpected tuple escapes
// visible when comparing revisions.
func BenchmarkBudgetedHostCallback(b *testing.B) {
	callback := FunctionValue(&NativeFunction{
		Name: "BenchmarkIdentity",
		Parameters: []NativeParameter{{Name: "value"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			return args[0], nil
		},
	})
	argument := NumberFromInt64(42)
	context := NewEvaluationContext()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := invokeHostFunctionWithBudgetedArg(callback, argument, context, "benchmark host callback"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBudgetedMCallback(b *testing.B) {
	program, diagnostics := parser.Parse("(value) => value")
	if len(diagnostics) != 0 {
		b.Fatalf("parse callback: %v", diagnostics)
	}
	callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if err != nil {
		b.Fatalf("evaluate callback: %v", err)
	}
	argument := NumberFromInt64(42)
	context := NewEvaluationContext()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := invokeMFunctionWithBudgetedArg(callback, argument, context, "benchmark M callback"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBudgetedHostCallbackTuple(b *testing.B) {
	for _, width := range []int{1, 2, 3} {
		b.Run(fmt.Sprintf("args_%d", width), func(b *testing.B) {
			parameters := make([]NativeParameter, width)
			arguments := make([]Value, width)
			for i := range parameters {
				parameters[i] = NativeParameter{Name: fmt.Sprintf("arg%d", i)}
				arguments[i] = NumberFromInt64(int64(i + 1))
			}
			callback := FunctionValue(&NativeFunction{
				Name:       "BenchmarkTupleIdentity",
				Parameters: parameters,
				Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
					return args[0], nil
				},
			})
			evaluation := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var err error
				switch width {
				case 1:
					_, err = invokeHostFunctionWithBudgetedArg(callback, arguments[0], evaluation, "benchmark host tuple")
				case 2:
					_, err = invokeHostFunctionWithBudgetedArgs2(callback, arguments[0], arguments[1], evaluation, "benchmark host tuple")
				case 3:
					_, err = invokeHostFunctionWithBudgetedArgs3(callback, arguments[0], arguments[1], arguments[2], evaluation, "benchmark host tuple")
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkBudgetedMCallbackTuple(b *testing.B) {
	sources := map[int]string{
		1: "(a) => a",
		2: "(a, b) => a",
		3: "(a, b, c) => a",
	}
	for _, width := range []int{1, 2, 3} {
		b.Run(fmt.Sprintf("args_%d", width), func(b *testing.B) {
			program, diagnostics := parser.Parse(sources[width])
			if len(diagnostics) != 0 {
				b.Fatalf("parse callback: %v", diagnostics)
			}
			callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
			if err != nil {
				b.Fatalf("evaluate callback: %v", err)
			}
			arguments := []Value{NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)}
			evaluation := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				switch width {
				case 1:
					_, err = invokeMFunctionWithBudgetedArg(callback, arguments[0], evaluation, "benchmark M tuple")
				case 2:
					_, err = invokeMFunctionWithBudgetedArgs2(callback, arguments[0], arguments[1], evaluation, "benchmark M tuple")
				case 3:
					_, err = invokeMFunctionWithBudgetedArgs3(callback, arguments[0], arguments[1], arguments[2], evaluation, "benchmark M tuple")
				}
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDirectHostCallbackTuple(b *testing.B) {
	for _, width := range []int{1, 2, 3} {
		b.Run(fmt.Sprintf("args_%d", width), func(b *testing.B) {
			parameters := make([]NativeParameter, width)
			arguments := make([]Value, width)
			for i := range parameters {
				parameters[i] = NativeParameter{Name: fmt.Sprintf("arg%d", i)}
				arguments[i] = NumberFromInt64(int64(i + 1))
			}
			callback := FunctionValue(&NativeFunction{
				Name:       "BenchmarkDirectHostTuple",
				Parameters: parameters,
				Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
					return args[0], nil
				},
			})
			evaluation := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := invokeHostFunction(callback, arguments, evaluation); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDirectMCallbackTuple(b *testing.B) {
	sources := map[int]string{1: "(a) => a", 2: "(a, b) => a", 3: "(a, b, c) => a"}
	for _, width := range []int{1, 2, 3} {
		b.Run(fmt.Sprintf("args_%d", width), func(b *testing.B) {
			program, diagnostics := parser.Parse(sources[width])
			if len(diagnostics) != 0 {
				b.Fatalf("parse callback: %v", diagnostics)
			}
			callback, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
			if err != nil {
				b.Fatalf("evaluate callback: %v", err)
			}
			arguments := make([]Value, width)
			for i := range arguments {
				arguments[i] = NumberFromInt64(int64(i + 1))
			}
			evaluation := NewEvaluationContext()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := invokeMFunction(callback, arguments, evaluation); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

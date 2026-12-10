package runtime

import (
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

package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestEvaluatorTryDoesNotSwallowHostCancellation(t *testing.T) {
	tests := []struct {
		name string
		hostError error
	}{
		{name: "canceled", hostError: context.Canceled},
		{name: "deadline exceeded", hostError: context.DeadlineExceeded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			environment := NewEnvironment(nil)
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			gate := FunctionValue(&NativeFunction{
				Name: "Abort",
				Contextual: func([]Value, *EvaluationContext) (Value, error) {
					if test.hostError == context.Canceled {
						cancel()
					}
					return Value{}, test.hostError
				},
			})
			if err := environment.Define("Abort", gate); err != nil {
				t.Fatal(err)
			}
			program, diagnostics := parser.Parse("try Abort()")
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			_, err := NewEvaluator().EvaluateWithContext(
				program.Expression,
				environment,
				NewEvaluationContextWithContext(host),
			)
			if !errors.Is(err, test.hostError) {
				t.Fatalf("EvaluateWithContext error=%v, want %v", err, test.hostError)
			}
		})
	}
}

func TestEvaluatorTryStillCatchesOrdinaryMErrors(t *testing.T) {
	program, diagnostics := parser.Parse(`try error Error.Record("DataFormat.Error", "invalid row")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	result, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	hasError, found := result.Field("HasError")
	if !found {
		t.Fatal("try result has no HasError field")
	}
	if flag, ok := hasError.Logical(); !ok || !flag {
		t.Fatalf("HasError=%v, want true", hasError)
	}
}

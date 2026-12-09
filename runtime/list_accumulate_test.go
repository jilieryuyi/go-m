package runtime

import (
	"unsafe"
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestListAccumulateMSource(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `List.Accumulate({1, 2, 3, 4}, 0, (state, current) => state + current)`, want: "10"},
		{source: `List.Accumulate({"a", "b", "c"}, "", (state, current) => state & current)`, want: `"abc"`},
		{source: `List.Accumulate({}, 17, (state, current) => state + current)`, want: "17"},
		{source: `List.Accumulate(List.Generate(() => 1, each _ <= 4, each _ + 1), 0, (state, current) => state + current)`, want: "10"},
		{source: `List.Accumulate({1, 2, 3}, {}, (state, current) => state & {current})`, want: "{1, 2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			program, diagnostics := parser.Parse(test.source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil {
				t.Fatalf("evaluate: %v", err)
			}
			if got := value.String(); got != test.want {
				t.Fatalf("result = %s, want %s", got, test.want)
			}
		})
	}
}

func TestListAccumulateValidatesArgumentsAndPreservesCallbackErrors(t *testing.T) {
	for _, source := range []string{
		`List.Accumulate(1, 0, (state, current) => state + current)`,
		`List.Accumulate({1}, 0, 1)`,
	} {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil {
				t.Fatal(err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
				t.Fatal("expected argument validation error")
			}
		})
	}

	program, diagnostics := parser.Parse(`List.Accumulate({1, 2}, 0, (state, current) => error "accumulate failed")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "accumulate failed") {
		t.Fatalf("callback error = %v, want original accumulator error", err)
	}
}

func TestListAccumulateUsesStreamingRowBudget(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Accumulate({1, 2, 3}, 0, (state, current) => state + current)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	context := NewEvaluationContextWithLimits(nil, 2, 4096)
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, context)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("evaluation error = %v, want row budget limit", err)
	}
}


func TestListAccumulateStandardLibraryUsesBudgetedAccumulatorDispatch(t *testing.T) {
	calls := 0
	accumulator := FunctionValue(&NativeFunction{
		Name: "BudgetedStandardLibraryAccumulate",
		Parameters: []NativeParameter{{Name: "state"}, {Name: "current"}},
		Contextual: func(args []Value, _ *EvaluationContext) (Value, error) {
			calls++
			return args[0], nil
		},
	})
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	if err := environment.Define("accumulator", accumulator); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`List.Accumulate({1}, 0, accumulator)`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}

	slotBytes := int64(unsafe.Sizeof(Value{}))
	limited := NewEvaluationContextWithLimits(nil, 10, 2*slotBytes-1)
	if _, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("limited standard-library Accumulate error = %v, want byte limit", err)
	}
	if calls != 0 {
		t.Fatalf("accumulator calls after rejected argument tuple = %d, want 0", calls)
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 2*slotBytes)
	result, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, admitted)
	if err != nil || result.String() != "0" {
		t.Fatalf("admitted standard-library Accumulate = %v, %v; want 0", result, err)
	}
	if calls != 1 {
		t.Fatalf("accumulator calls after admitted tuple = %d, want 1", calls)
	}
}

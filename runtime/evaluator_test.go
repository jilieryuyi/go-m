package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateSource(t *testing.T, source string) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	if program.Expression == nil {
		t.Fatalf("source %q did not produce an expression", source)
	}
	return NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
}

func TestEvaluatorLiteralValues(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"null", "null"},
		{"true", "true"},
		{"false", "false"},
		{"42", "42"},
		{"""" + "hello" + """", """" + "hello" + """"},
	}
	for _, test := range tests {
		got, err := evaluateSource(t, test.source)
		if err != nil || got.String() != test.want {
			t.Errorf("Evaluate(%q) = %v, %v; want %s", test.source, got, err, test.want)
		}
	}
}

func TestEvaluatorLetBindingsAreLazyAndMutuallyVisible(t *testing.T) {
	got, err := evaluateSource(t, "let unused = missing in 42")
	if err != nil || got.String() != "42" {
		t.Fatalf("unused binding was evaluated: %v, %v", got, err)
	}

	got, err = evaluateSource(t, "let first = second, second = 7 in first")
	if err != nil || got.String() != "7" {
		t.Fatalf("forward let reference = %v, %v", got, err)
	}
}

func TestEvaluatorDetectsRecursiveLetCycle(t *testing.T) {
	_, err := evaluateSource(t, "let a = b, b = a in a")
	if !errors.Is(err, ErrCyclicThunk) {
		t.Fatalf("recursive let error = %v, want ErrCyclicThunk", err)
	}
}

func TestEvaluatorCreatesAndInvokesClosure(t *testing.T) {
	got, err := evaluateSource(t, "let addOne = (x) => x in addOne(5)")
	if err != nil || got.String() != "5" {
		t.Fatalf("function invocation = %v, %v", got, err)
	}
}

func TestEvaluatorMapsNamedClosureArguments(t *testing.T) {
	got, err := evaluateSource(t, "let combine = (left, right) => left in combine(right = 9, left = 4)")
	if err != nil || got.String() != "4" {
		t.Fatalf("named argument invocation = %v, %v", got, err)
	}
}

func TestEvaluatorRejectsUnsupportedExpression(t *testing.T) {
	program, diagnostics := parser.Parse("1 + 2")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if !errors.Is(err, ErrUnsupportedExpression) {
		t.Fatalf("unsupported expression error = %v", err)
	}
}

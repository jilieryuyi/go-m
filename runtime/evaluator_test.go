package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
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
		{"\"hello\"", "\"hello\""},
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
	program, diagnostics := parser.Parse("...")
	if len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, NewEnvironment(nil))
	if !errors.Is(err, ErrUnsupportedExpression) {
		t.Fatalf("unsupported expression error = %v", err)
	}
}


func TestEvaluatorDoesNotForceUnusedFunctionArgument(t *testing.T) {
	got, err := evaluateSource(t, `let ignore = (value) => 42 in ignore(error "unused argument")`)
	if err != nil || got.String() != "42" {
		t.Fatalf("unused function argument was evaluated: %v, %v", got, err)
	}
}

func TestEvaluatorForcesFunctionArgumentWhenParameterIsRead(t *testing.T) {
	_, err := evaluateSource(t, `let identity = (value) => value in identity(error "required argument")`)
	if err == nil {
		t.Fatal("expected demanded function argument to propagate its error")
	}
}

func TestEvaluatorLazilyBindsNamedFunctionArguments(t *testing.T) {
	got, err := evaluateSource(t, `let choose = (first, second) => first in choose(second = error "unused", first = 7)`)
	if err != nil || got.String() != "7" {
		t.Fatalf("named lazy function arguments = %v, %v", got, err)
	}
}

func TestEvaluatorMemoizesFunctionArgumentThunk(t *testing.T) {
	got, err := evaluateSource(t, `let twice = (value) => value + value in twice(21)`)
	if err != nil || got.String() != "42" {
		t.Fatalf("memoized function argument = %v, %v", got, err)
	}
}


func TestEvaluatorEnforcesTypedFunctionParameters(t *testing.T) {
	got, err := evaluateSource(t, `let identity = (value as number) => value in identity(42)`)
	if err != nil || got.String() != "42" {
		t.Fatalf("typed function parameter = %v, %v", got, err)
	}
	_, err = evaluateSource(t, `let identity = (value as number) => value in identity("42")`)
	if !errors.Is(err, ErrFunctionTypeMismatch) {
		t.Fatalf("typed function argument error = %v, want ErrFunctionTypeMismatch", err)
	}
}

func TestEvaluatorTypedFunctionParameterRemainsLazy(t *testing.T) {
	got, err := evaluateSource(t, `let ignore = (value as number) => 42 in ignore("not a number")`)
	if err != nil || got.String() != "42" {
		t.Fatalf("unused typed argument was evaluated: %v, %v", got, err)
	}
}

func TestEvaluatorOptionalTypedParameterAcceptsNull(t *testing.T) {
	got, err := evaluateSource(t, `let identity = (optional value as number) => value in identity()`)
	if err != nil || got.Kind() != KindNull {
		t.Fatalf("omitted optional typed parameter = %v, %v", got, err)
	}
}

func TestEvaluatorEnforcesFunctionReturnType(t *testing.T) {
	_, err := evaluateSource(t, `let invalid = (value) as number => "not a number" in invalid(1)`)
	if !errors.Is(err, ErrFunctionTypeMismatch) {
		t.Fatalf("typed function return error = %v, want ErrFunctionTypeMismatch", err)
	}
}


func TestEvaluatorPassesTypedFunctionsAsHigherOrderArguments(t *testing.T) {
	got, err := evaluateSource(t, `let apply = (f as function (value as number) as number, input as number) => f(input), increment = (value as number) as number => value + 1 in apply(increment, 41)`)
	if err != nil || got.String() != "42" { t.Fatalf("higher-order function call = %v, %v", got, err) }
}

func TestEvaluatorAcceptsHigherOrderFunctionWithDifferentParameterName(t *testing.T) {
	// Formal parameter names are not part of function-type compatibility, so a
	// value whose parameter is called `input` still satisfies a contract that
	// names it `value`.
	got, err := evaluateSource(t, `let apply = (f as function (value as number) as number) => f(1), increment = (input as number) as number => input + 1 in apply(increment)`)
	if err != nil || got.String() != "2" { t.Fatalf("higher-order function call = %v, %v; want 2", got, err) }
}


func TestEvaluatorAcceptsNativeFunctionWithContravariantParameter(t *testing.T) {
	anyType := semantic.AnyType()
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	native := &NativeFunction{Name: "incrementAny", Parameters: []NativeParameter{{Name: "value", Type: &anyType}}, ReturnType: &numberType, Implementation: func(arguments []Value) (Value, error) { return NumberFromInt64(42), nil }}
	environment := NewEnvironment(nil)
	if err := environment.Define("incrementAny", FunctionValue(native)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("let apply = (f as function (value as number) as number) => f(41) in apply(incrementAny)")
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	got, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil || got.String() != "42" { t.Fatalf("contravariant native function argument = %v, %v; want 42", got, err) }
}

func TestEvaluatorRejectsNativeFunctionWithNarrowerParameter(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	native := &NativeFunction{Name: "incrementText", Parameters: []NativeParameter{{Name: "value", Type: &textType}}, ReturnType: &numberType, Implementation: func(arguments []Value) (Value, error) { return NumberFromInt64(42), nil }}
	environment := NewEnvironment(nil)
	if err := environment.Define("incrementText", FunctionValue(native)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse("let apply = (f as function (value as number) as number) => f(41) in apply(incrementText)")
	if len(diagnostics) != 0 { t.Fatal(diagnostics) }
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if !errors.Is(err, ErrFunctionTypeMismatch) { t.Fatalf("narrow native function parameter error = %v, want ErrFunctionTypeMismatch", err) }
}


func TestEvaluatorSupportsRecursiveFunctionBinding(t *testing.T) {
	got, err := evaluateSource(t, "let factorial = (n) => if n = 0 then 1 else n * @factorial(n - 1) in factorial(6)")
	if err != nil || got.String() != "720" {
		t.Fatalf("recursive factorial = %v, %v; want 720", got, err)
	}
}

func TestEvaluatorSupportsMutuallyRecursiveFunctions(t *testing.T) {
	source := "let isEven = (n) => if n = 0 then true else @isOdd(n - 1), isOdd = (n) => if n = 0 then false else @isEven(n - 1) in isEven(10)"
	got, err := evaluateSource(t, source)
	logical, ok := got.Logical()
	if err != nil || !ok || !logical {
		t.Fatalf("mutually recursive functions = %v, %v; want true", got, err)
	}
}

func TestEvaluatorReturnsFunctionFromFunctionAndCapturesOuterScope(t *testing.T) {
	got, err := evaluateSource(t, "let makeAdder = (base) => (value) => base + value, addTen = makeAdder(10) in addTen(32)")
	if err != nil || got.String() != "42" {
		t.Fatalf("returned closure = %v, %v; want 42", got, err)
	}
}

func TestEvaluatorRejectsTypedNilExpression(t *testing.T) {
	var expression ast.Expr = (*ast.BinaryExpr)(nil)
	_, err := NewEvaluator().Evaluate(expression, NewEnvironment(nil))
	if !errors.Is(err, ErrUnsupportedExpression) {
		t.Fatalf("typed nil expression error = %v, want ErrUnsupportedExpression", err)
	}
}

func TestNilEvaluatorReturnsError(t *testing.T) {
	var evaluator *Evaluator
	_, err := evaluator.Evaluate(&ast.Literal{}, NewEnvironment(nil))
	if err == nil || err.Error() != "nil M evaluator" {
		t.Fatalf("nil evaluator error = %v, want explicit error", err)
	}
}

func TestEvaluatorMetadataExpressionAttachesRecordWithoutChangingValue(t *testing.T) {
	got, err := evaluateSource(t, "42 meta [Source = \"unit\", Rank = 3]")
	if err != nil { t.Fatal(err) }
	if got.Kind() != KindNumber || got.String() != "42" {
		t.Fatalf("metadata expression changed value: %v (%v)", got, got.Kind())
	}
	metadata, ok := got.Metadata()
	if !ok { t.Fatal("metadata was not attached") }
	source, found, err := metadata.FieldWithContext("Source", NewEvaluationContext())
	if text, ok := source.Text(); err != nil || !found || !ok || text != "unit" {
		t.Fatalf("Source metadata = %v, %v, %v", source, found, err)
	}
	rank, found, err := metadata.FieldWithContext("Rank", NewEvaluationContext())
	if err != nil || !found || rank.String() != "3" {
		t.Fatalf("Rank metadata = %v, %v, %v", rank, found, err)
	}
}

func TestEvaluatorMetadataExpressionRejectsNonRecordMetadata(t *testing.T) {
	for _, source := range []string{"42 meta 1", "42 meta null"} {
		if _, err := evaluateSource(t, source); err == nil {
			t.Errorf("expected non-record metadata error for %q", source)
		}
	}
}

func TestEvaluatorMetadataExpressionPropagatesMetadataEvaluationError(t *testing.T) {
	_, err := evaluateSource(t, "42 meta error \"metadata failed\"")
	if err == nil || !strings.Contains(err.Error(), "metadata failed") {
		t.Fatalf("metadata error = %v", err)
	}
}

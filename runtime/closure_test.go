package runtime

import (
	"errors"
	"context"
	"fmt"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func identifier(name string) *ast.Identifier {
	return &ast.Identifier{Name: name}
}

func function(parameters ...*ast.Parameter) *ast.FunctionExpr {
	return &ast.FunctionExpr{
		Parameters: parameters,
		Body:       &ast.Identifier{Name: "body"},
	}
}

func TestClosureCapturesLexicalEnvironment(t *testing.T) {
	captured := NewEnvironment(nil)
	if err := captured.Define("captured", TextValue("outer")); err != nil {
		t.Fatal(err)
	}
	evaluator := ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("captured")
	})
	closure, err := NewClosure(function(), captured, evaluator)
	if err != nil {
		t.Fatal(err)
	}
	got, err := closure.Invoke(nil)
	if err != nil || got.String() != "\"outer\"" {
		t.Fatalf("closure result = %v, %v", got, err)
	}
	if closure.CapturedEnvironment() != captured {
		t.Fatal("closure did not retain its lexical environment")
	}
}

func TestClosureBindsParametersInFreshChildScope(t *testing.T) {
	captured := NewEnvironment(nil)
	_ = captured.Define("x", NumberFromInt64(10))
	fn := function(&ast.Parameter{Name: identifier("x")})
	evaluator := ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("x")
	})
	closure, err := NewClosure(fn, captured, evaluator)
	if err != nil {
		t.Fatal(err)
	}
	got, err := closure.Invoke([]Value{NumberFromInt64(20)})
	if err != nil || got.String() != "20" {
		t.Fatalf("parameter binding = %v, %v", got, err)
	}
	parent, err := captured.Get("x")
	if err != nil || parent.String() != "10" {
		t.Fatalf("captured scope was modified: %v, %v", parent, err)
	}
}

func TestClosureOptionalParameterDefaultsToNull(t *testing.T) {
	fn := function(&ast.Parameter{Name: identifier("required")}, &ast.Parameter{Name: identifier("optional"), Optional: true})
	evaluator := ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("optional")
	})
	closure, err := NewClosure(fn, NewEnvironment(nil), evaluator)
	if err != nil {
		t.Fatal(err)
	}
	got, err := closure.Invoke([]Value{NumberFromInt64(1)})
	if err != nil || got.Kind() != KindNull {
		t.Fatalf("optional parameter = %v, %v", got, err)
	}
}

func TestClosureRejectsInvalidArity(t *testing.T) {
	fn := function(&ast.Parameter{Name: identifier("required")}, &ast.Parameter{Name: identifier("optional"), Optional: true})
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
		return NullValue(), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := closure.Invoke(nil); !errors.Is(err, ErrInvalidArity) {
		t.Fatalf("missing required argument error = %v", err)
	}
	if _, err := closure.Invoke([]Value{NullValue(), NullValue(), NullValue()}); !errors.Is(err, ErrInvalidArity) {
		t.Fatalf("excess argument error = %v", err)
	}
}

func TestClosureRejectsDuplicateParameters(t *testing.T) {
	fn := function(&ast.Parameter{Name: identifier("x")}, &ast.Parameter{Name: identifier("x")})
	if _, err := NewClosure(fn, NewEnvironment(nil), nil); !errors.Is(err, ErrDuplicateParameter) {
		t.Fatalf("duplicate parameter error = %v", err)
	}
}

func TestClosureRequiresEvaluatorOnInvocation(t *testing.T) {
	closure, err := NewClosure(function(), NewEnvironment(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := closure.Invoke(nil); !errors.Is(err, ErrMissingBodyEvaluator) {
		t.Fatalf("missing evaluator error = %v", err)
	}
	if got := closure.Call(nil); got.Kind() != KindError {
		t.Fatalf("Callable.Call should translate invocation failure to error value: %v", got)
	}
}

func TestClosureSeesLaterRecursiveSlotInitialization(t *testing.T) {
	captured := NewEnvironment(nil)
	if err := captured.Declare("later"); err != nil {
		t.Fatal(err)
	}
	evaluator := ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("later")
	})
	closure, err := NewClosure(function(), captured, evaluator)
	if err != nil {
		t.Fatal(err)
	}
	if err := captured.Initialize("later", TextValue("ready")); err != nil {
		t.Fatal(err)
	}
	got, err := closure.Invoke(nil)
	if err != nil || got.String() != "\"ready\"" {
		t.Fatalf("closure did not observe initialized captured slot: %v, %v", got, err)
	}
}


// BenchmarkClosureInvokeEightParameters measures call-frame construction and
// parameter lookup independently from parsing and AST evaluation.
func BenchmarkClosureInvokeEightParameters(b *testing.B) {
	captured := NewEnvironment(nil)
	parameters := make([]*ast.Parameter, 8)
	arguments := make([]Value, 8)
	for i := range parameters {
		parameters[i] = &ast.Parameter{Name: identifier(fmt.Sprintf("p%d", i))}
		arguments[i] = NumberFromInt64(int64(i))
	}
	evaluator := ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("p7")
	})
	closure, err := NewClosure(function(parameters...), captured, evaluator)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := closure.Invoke(arguments); err != nil {
			b.Fatal(err)
		}
	}
}


func TestClosureEnforcesParameterTypeWhenArgumentIsForced(t *testing.T) {
	fn := function(&ast.Parameter{
		Name: identifier("value"),
		Type: &ast.PrimitiveType{Name: "number"},
	})
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("value")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := closure.Invoke([]Value{NumberFromInt64(42)}); err != nil || got.String() != "42" {
		t.Fatalf("valid typed argument = %v, %v", got, err)
	}
	if _, err := closure.Invoke([]Value{TextValue("42")}); !errors.Is(err, ErrFunctionTypeMismatch) {
		t.Fatalf("invalid typed argument error = %v, want ErrFunctionTypeMismatch", err)
	}
}

func TestClosureParameterTypeCheckPreservesLazyArguments(t *testing.T) {
	fn := function(&ast.Parameter{
		Name: identifier("unused"),
		Type: &ast.PrimitiveType{Name: "number"},
	})
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
		return TextValue("not forced"), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	argument := NewThunk(func(*EvaluationContext) (Value, error) {
		return TextValue("wrong type"), nil
	})
	got, err := closure.InvokeWithThunks([]*Thunk{argument}, NewEvaluationContext())
	if err != nil || got.String() != "\"not forced\"" {
		t.Fatalf("unused typed argument was forced: %v, %v", got, err)
	}
}

func TestClosureOptionalTypedParameterAcceptsOmittedNull(t *testing.T) {
	fn := function(&ast.Parameter{
		Name: identifier("value"),
		Type: &ast.PrimitiveType{Name: "number"},
		Optional: true,
	})
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("value")
	}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := closure.Invoke(nil)
	if err != nil || got.Kind() != KindNull {
		t.Fatalf("omitted optional typed parameter = %v, %v", got, err)
	}
}

func TestClosureEnforcesReturnType(t *testing.T) {
	fn := function()
	fn.ReturnType = &ast.PrimitiveType{Name: "number"}
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
		return TextValue("wrong"), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := closure.Invoke(nil); !errors.Is(err, ErrFunctionTypeMismatch) {
		t.Fatalf("return type mismatch error = %v, want ErrFunctionTypeMismatch", err)
	}
}


func TestClosureOptionalTypedParameterDistinguishesOmissionFromNull(t *testing.T) {
	fn := function(&ast.Parameter{
		Name: identifier("value"),
		Optional: true,
		Type: &ast.PrimitiveType{Name: "number"},
	})
	closure, err := NewClosure(fn, NewEnvironment(nil), ExpressionEvaluatorFunc(func(_ ast.Expr, env *Environment) (Value, error) {
		return env.Get("value")
	}))
	if err != nil { t.Fatal(err) }

	omitted, err := closure.InvokeWithThunks([]*Thunk{nil}, NewEvaluationContext())
	if err != nil || omitted.Kind() != KindNull {
		t.Fatalf("omitted optional typed parameter = %v, %v", omitted, err)
	}
	explicitNull := NewThunk(func(*EvaluationContext) (Value, error) { return NullValue(), nil })
	if _, err := closure.InvokeWithThunks([]*Thunk{explicitNull}, NewEvaluationContext()); !errors.Is(err, ErrFunctionTypeMismatch) {
		t.Fatalf("explicit null should be checked against non-nullable annotation, got %v", err)
	}
}


func TestClosureDoesNotPublishResultAfterCancellation(t *testing.T) {
	hostContext, cancel := context.WithCancel(context.Background())
	evaluator := ExpressionEvaluatorFunc(func(ast.Expr, *Environment) (Value, error) {
		cancel()
		return NumberFromInt64(42), nil
	})
	closure, err := NewClosure(function(), NewEnvironment(nil), evaluator)
	if err != nil {
		t.Fatal(err)
	}
	_, err = closure.InvokeWithContext(nil, NewEvaluationContextWithContext(hostContext))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("closure invocation error = %v, want context.Canceled", err)
	}
}


func TestClosureSnapshotsFunctionASTAndSignature(t *testing.T) {
	fn := &ast.FunctionExpr{
		Parameters: []*ast.Parameter{{Name: identifier("value"), Type: &ast.PrimitiveType{Name: "number"}}},
		ReturnType: &ast.PrimitiveType{Name: "number"},
		Body: &ast.Identifier{Name: "value"},
	}
	closure, err := NewClosure(fn, NewEnvironment(nil), NewEvaluator())
	if err != nil { t.Fatal(err) }
	fn.Parameters[0].Name.Name = "renamed"
	fn.Parameters[0].Type.(*ast.PrimitiveType).Name = "text"
	fn.ReturnType.(*ast.PrimitiveType).Name = "text"
	fn.Body.(*ast.Identifier).Name = "missing"
	signature := closure.FunctionType()
	if signature.Parameters[0].Name != "value" || signature.Parameters[0].Type.String() != "number" || signature.Return.String() != "number" {
		t.Fatalf("closure signature changed after source AST mutation: %s", signature.String())
	}
	got, err := closure.Invoke([]Value{NumberFromInt64(42)})
	if err != nil || got.String() != "42" { t.Fatalf("closure execution changed after source AST mutation: %v, %v", got, err) }
	exposed := closure.Function()
	exposed.Body.(*ast.Identifier).Name = "alsoMissing"
	got, err = closure.Invoke([]Value{NumberFromInt64(7)})
	if err != nil || got.String() != "7" { t.Fatalf("mutating exposed function copy changed closure: %v, %v", got, err) }
}

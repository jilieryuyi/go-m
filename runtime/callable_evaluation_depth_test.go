package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func TestNativeImplementationsShareEvaluationDepthBudget(t *testing.T) {
	expression := &ast.Literal{Kind: token.Number, Value: "1"}
	evaluator := NewEvaluator()
	for _, mode := range []string{"eager", "contextual", "lazy"} {
		t.Run(mode, func(t *testing.T) {
			function := &NativeFunction{Name: "depth"}
			var ctx *EvaluationContext
			switch mode {
			case "eager":
				function.Implementation = func([]Value) (Value, error) {
					return evaluator.EvaluateWithContext(expression, NewEnvironment(nil), ctx)
				}
			case "contextual":
				function.Contextual = func(_ []Value, ctx *EvaluationContext) (Value, error) {
					return evaluator.EvaluateWithContext(expression, NewEnvironment(nil), ctx)
				}
			case "lazy":
				function.Parameters = []NativeParameter{{Name: "unused"}}
				function.Lazy = func(_ []*Thunk, ctx *EvaluationContext) (Value, error) {
					return evaluator.EvaluateWithContext(expression, NewEnvironment(nil), ctx)
				}
			}
			ctx = NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
			var got Value
			var err error
			if mode == "lazy" {
				got, err = function.InvokeWithThunks([]*Thunk{NewThunk(func(*EvaluationContext) (Value, error) {
					return NumberFromInt64(2), nil
				})}, ctx)
			} else {
				got, err = function.Invoke(nil, ctx)
			}
			if !errors.Is(err, ErrEvaluationDepthLimit) {
				t.Fatalf("native invocation = %v, %v; want depth limit", got, err)
			}
			if depth := ctx.DepthConsumed(); depth != 0 {
				t.Fatalf("native callback leaked depth frames: %d", depth)
			}
		})
	}
}

type contextualDepthEvaluator struct{}

func (contextualDepthEvaluator) Evaluate(expression ast.Expr, environment *Environment) (Value, error) {
	return NewEvaluator().Evaluate(expression, environment)
}

func (contextualDepthEvaluator) EvaluateWithContext(expression ast.Expr, environment *Environment, context *EvaluationContext) (Value, error) {
	return NewEvaluator().EvaluateWithContext(expression, environment, context)
}

func TestClosureInvocationSharesEvaluationDepthBudget(t *testing.T) {
	function := &ast.FunctionExpr{Body: &ast.Literal{Kind: token.Number, Value: "1"}}
	closure, err := NewClosure(function, NewEnvironment(nil), contextualDepthEvaluator{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1<<20, 1)
	_, err = closure.InvokeWithContext(nil, ctx)
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("closure invocation error = %v, want depth limit", err)
	}
	if depth := ctx.DepthConsumed(); depth != 0 {
		t.Fatalf("closure invocation leaked depth frames: %d", depth)
	}
}

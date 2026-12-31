package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/token"
)

func TestEvaluatorEnforcesSharedDepthBudget(t *testing.T) {
	var expression ast.Expr = &ast.Literal{Kind: token.Number, Value: "1"}
	for i := 0; i < DefaultEvaluationDepthLimit+32; i++ {
		expression = &ast.ParenthesizedExpr{Expression: expression}
	}
	context := NewEvaluationContext()
	_, err := NewEvaluator().EvaluateWithContext(expression, NewEnvironment(nil), context)
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("deep evaluation error = %v, want ErrEvaluationDepthLimit", err)
	}
	if got := context.DepthConsumed(); got != 0 {
		t.Fatalf("depth budget leaked after failed evaluation: %d", got)
	}
}

func TestEvaluationDepthBudgetAllowsOrdinaryNesting(t *testing.T) {
	var expression ast.Expr = &ast.Literal{Kind: token.Number, Value: "1"}
	for i := 0; i < 64; i++ {
		expression = &ast.ParenthesizedExpr{Expression: expression}
	}
	context := NewEvaluationContext()
	_, err := NewEvaluator().EvaluateWithContext(expression, NewEnvironment(nil), context)
	if err != nil {
		t.Fatalf("ordinary nested evaluation failed: %v", err)
	}
	if got := context.DepthConsumed(); got != 0 {
		t.Fatalf("depth budget leaked after successful evaluation: %d", got)
	}
}

func TestEvaluationDepthLimitCanBeConfigured(t *testing.T) {
	const limit = 12
	var expression ast.Expr = &ast.Literal{Kind: token.Number, Value: "1"}
	for i := 0; i < limit+1; i++ {
		expression = &ast.ParenthesizedExpr{Expression: expression}
	}
	ctx := NewEvaluationContextWithExecutionLimits(nil, 100, 1024, limit)
	if got := ctx.DepthLimit(); got != limit {
		t.Fatalf("DepthLimit() = %d, want %d", got, limit)
	}
	_, err := NewEvaluator().EvaluateWithContext(expression, NewEnvironment(nil), ctx)
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("evaluation error = %v, want depth limit", err)
	}
	if got := ctx.DepthConsumed(); got != 0 {
		t.Fatalf("depth budget leaked: %d", got)
	}
}

func TestEvaluationDepthLimitDefaultsForNonPositiveValue(t *testing.T) {
	for _, limit := range []int{0, -1} {
		ctx := NewEvaluationContextWithExecutionLimits(nil, 10, 1024, limit)
		if got := ctx.DepthLimit(); got != DefaultEvaluationDepthLimit {
			t.Fatalf("DepthLimit() with %d = %d, want %d", limit, got, DefaultEvaluationDepthLimit)
		}
	}
}

func TestRecursiveClosureSharesEvaluationDepthBudget(t *testing.T) {
	program, diagnostics := parser.Parse("let loop = (n) => if n = 0 then 0 else @loop(n - 1) in loop(600)")
	if len(diagnostics) != 0 {
		t.Fatalf("parse recursive closure: %v", diagnostics)
	}
	ctx := NewEvaluationContext()
	_, err := NewEvaluator().EvaluateWithContext(program.Expression, NewEnvironment(nil), ctx)
	if !errors.Is(err, ErrEvaluationDepthLimit) {
		t.Fatalf("recursive closure error = %v, want depth limit", err)
	}
	if got := ctx.DepthConsumed(); got != 0 {
		t.Fatalf("recursive closure leaked depth frames: %d", got)
	}
}

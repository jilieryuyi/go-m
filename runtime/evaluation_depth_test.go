package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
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

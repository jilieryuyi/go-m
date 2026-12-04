package runtime

import (
	"fmt"

	"github.com/jilieryuyi/go-m/ast"
)

// ExecutionPlan is a reusable, immutable snapshot of one M expression.
// It owns a deep-cloned AST so callers may safely reuse the plan after
// mutating or discarding the parser-owned source tree.
//
// The first implementation deliberately reuses the established evaluator:
// this provides stable ownership and amortizes AST cloning without changing
// lazy evaluation, closure capture, or error semantics. It is not yet a
// bytecode compiler or a precompiled per-node dispatch graph.
type ExecutionPlan struct {
	evaluator *Evaluator
	root      ast.Expr
}

// CompileExpression snapshots expression into a reusable execution plan.
// The source AST remains caller-owned and may be mutated after this returns.
func (e *Evaluator) CompileExpression(expression ast.Expr) (plan *ExecutionPlan, err error) {
	if e == nil {
		return nil, fmt.Errorf("nil M evaluator")
	}
	if expression == nil || isTypedNilExpression(expression) {
		return nil, fmt.Errorf("%w: nil expression", ErrUnsupportedExpression)
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			plan = nil
			err = fmt.Errorf("%w: cannot snapshot AST: %v", ErrUnsupportedExpression, recovered)
		}
	}()
	snapshot := ast.CloneExpr(expression)
	if snapshot == nil || isTypedNilExpression(snapshot) {
		return nil, fmt.Errorf("%w: nil expression", ErrUnsupportedExpression)
	}
	return &ExecutionPlan{evaluator: e, root: snapshot}, nil
}

func isTypedNilExpression(expression ast.Expr) bool {
	if expression == nil {
		return false
	}
	// AST implementations are pointer-backed; reflect is avoided here because
	// CompileExpression only needs the same typed-nil boundary as the evaluator.
	switch node := expression.(type) {
	case *ast.Identifier:
		return node == nil
	case *ast.Literal:
		return node == nil
	case *ast.ParenthesizedExpr:
		return node == nil
	case *ast.LetExpr:
		return node == nil
	case *ast.IfExpr:
		return node == nil
	case *ast.UnaryExpr:
		return node == nil
	case *ast.BinaryExpr:
		return node == nil
	case *ast.AsExpr:
		return node == nil
	case *ast.IsExpr:
		return node == nil
	case *ast.TypeValueExpr:
		return node == nil
	case *ast.MetadataExpr:
		return node == nil
	case *ast.EachExpr:
		return node == nil
	case *ast.FunctionExpr:
		return node == nil
	case *ast.InvokeExpr:
		return node == nil
	case *ast.FieldAccessExpr:
		return node == nil
	case *ast.ProjectionExpr:
		return node == nil
	case *ast.ItemAccessExpr:
		return node == nil
	case *ast.ListExpr:
		return node == nil
	case *ast.ListRangeExpr:
		return node == nil
	case *ast.NotImplementedExpr:
		return node == nil
	case *ast.SectionAccessExpr:
		return node == nil
	case *ast.RecordExpr:
		return node == nil
	case *ast.ErrorExpr:
		return node == nil
	case *ast.TryExpr:
		return node == nil
	default:
		return false
	}
}

// Evaluate runs the plan with a fresh lazy-evaluation context.
func (p *ExecutionPlan) Evaluate(environment *Environment) (Value, error) {
	return p.EvaluateWithContext(environment, NewEvaluationContext())
}

// EvaluateWithContext runs the immutable plan in an environment. A plan can
// be reused with different environments and contexts, including concurrently.
func (p *ExecutionPlan) EvaluateWithContext(environment *Environment, context *EvaluationContext) (Value, error) {
	if p == nil || p.evaluator == nil || p.root == nil {
		return Value{}, fmt.Errorf("invalid M execution plan")
	}
	return p.evaluator.EvaluateWithContext(p.root, environment, context)
}

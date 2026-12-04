package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func compileSource(t *testing.T, source string) (*ExecutionPlan, *ast.Program) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse(%q) diagnostics: %v", source, diagnostics)
	}
	plan, err := NewEvaluator().CompileExpression(program.Expression)
	if err != nil {
		t.Fatalf("CompileExpression(%q): %v", source, err)
	}
	return plan, program
}

func TestExecutionPlanSnapshotsSourceAST(t *testing.T) {
	plan, program := compileSource(t, "40 + 2")
	binary := program.Expression.(*ast.BinaryExpr)
	binary.Left.(*ast.Literal).Value = "100"
	binary.Right.(*ast.Literal).Value = "200"

	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("plan result after source AST mutation = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanCanBeReusedAcrossEnvironments(t *testing.T) {
	plan, _ := compileSource(t, "input + 1")
	for _, test := range []struct {
		input int64
		want  string
	}{{41, "42"}, {9, "10"}, {-1, "0"}} {
		environment := NewEnvironment(nil)
		if err := environment.Define("input", NumberFromInt64(test.input)); err != nil {
			t.Fatal(err)
		}
		got, err := plan.Evaluate(environment)
		if err != nil || got.String() != test.want {
			t.Fatalf("plan with input %d = %v, %v; want %s", test.input, got, err, test.want)
		}
	}
}

func TestExecutionPlanPreservesLazyLetEvaluation(t *testing.T) {
	plan, _ := compileSource(t, "let unused = missing in 42")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil || got.String() != "42" {
		t.Fatalf("lazy plan result = %v, %v; want 42", got, err)
	}
}

func TestExecutionPlanPreservesLazyListElements(t *testing.T) {
	plan, _ := compileSource(t, "{42, missing}")
	got, err := plan.Evaluate(NewEnvironment(nil))
	if err != nil {
		t.Fatalf("evaluating list plan eagerly forced an item: %v", err)
	}
	first, err := got.ListItem(nil, 0)
	if err != nil || first.String() != "42" {
		t.Fatalf("first list item = %v, %v; want 42", first, err)
	}
	if _, err := got.ListItem(nil, 1); err == nil {
		t.Fatal("expected forcing the second list item to fail")
	}
}

func TestExecutionPlanRejectsNilAndTypedNilExpressions(t *testing.T) {
	evaluator := NewEvaluator()
	if _, err := evaluator.CompileExpression(nil); err == nil {
		t.Fatal("CompileExpression(nil) unexpectedly succeeded")
	}
	var expression ast.Expr = (*ast.BinaryExpr)(nil)
	if _, err := evaluator.CompileExpression(expression); err == nil {
		t.Fatal("CompileExpression(typed nil) unexpectedly succeeded")
	}
	var nilEvaluator *Evaluator
	if _, err := nilEvaluator.CompileExpression(&ast.Literal{}); err == nil {
		t.Fatal("nil evaluator unexpectedly compiled an expression")
	}
}

func TestExecutionPlanRejectsNilReceiver(t *testing.T) {
	var plan *ExecutionPlan
	if _, err := plan.Evaluate(NewEnvironment(nil)); err == nil {
		t.Fatal("nil plan unexpectedly evaluated")
	}
}

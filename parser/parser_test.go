package parser

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func parseOK(t *testing.T, source string) ast.Expr {
	t.Helper()
	program, diagnostics := Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("Parse(%q) diagnostics: %v", source, diagnostics)
	}
	if program == nil || program.Expression == nil {
		t.Fatalf("Parse(%q) returned no expression", source)
	}
	return program.Expression
}

func TestArithmeticPrecedence(t *testing.T) {
	expr := parseOK(t, "1 + 2 * 3")
	add, ok := expr.(*ast.BinaryExpr)
	if !ok || add.Operator != token.Plus {
		t.Fatalf("root = %#v, want addition", expr)
	}
	mul, ok := add.Right.(*ast.BinaryExpr)
	if !ok || mul.Operator != token.Star {
		t.Fatalf("right = %#v, want multiplication", add.Right)
	}
}

func TestLetAndIfExpressions(t *testing.T) {
	expr := parseOK(t, "let x = 1, y = x + 2 in if y > 2 then true else false")
	let, ok := expr.(*ast.LetExpr)
	if !ok || len(let.Bindings) != 2 {
		t.Fatalf("root = %#v, want let with two bindings", expr)
	}
	conditional, ok := let.In.(*ast.IfExpr)
	if !ok {
		t.Fatalf("let body = %#v, want if", let.In)
	}
	if _, ok := conditional.Condition.(*ast.BinaryExpr); !ok {
		t.Fatalf("condition = %#v, want binary expression", conditional.Condition)
	}
}

func TestListRecordAndPostfixExpressions(t *testing.T) {
	expr := parseOK(t, "[answer = {1, 2, 3}{0}, nested = [ok = true]].answer")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok {
		t.Fatalf("root = %#v, want field access", expr)
	}
	record, ok := field.Target.(*ast.RecordExpr)
	if !ok || len(record.Fields) != 2 {
		t.Fatalf("target = %#v, want two-field record", field.Target)
	}
}

func TestFunctionInvocationAndUnaryExpression(t *testing.T) {
	expr := parseOK(t, "-Number.Abs(1)")
	unary, ok := expr.(*ast.UnaryExpr)
	if !ok || unary.Operator != token.Minus {
		t.Fatalf("root = %#v, want unary minus", expr)
	}
	call, ok := unary.Operand.(*ast.InvokeExpr)
	if !ok || len(call.Arguments) != 1 {
		t.Fatalf("operand = %#v, want one-argument invocation", unary.Operand)
	}
}

func TestParserReportsLexicalAndSyntaxErrors(t *testing.T) {
	_, diagnostics := Parse("let x = # in x")
	if len(diagnostics) == 0 {
		t.Fatal("expected diagnostics for malformed source")
	}
}

func TestSourceSpansCoverCompositeExpressions(t *testing.T) {
	expr := parseOK(t, "(10 + 20)")
	span := expr.GetSpan()
	if span.Start.Offset != 0 || span.End.Offset <= span.Start.Offset {
		t.Fatalf("invalid parenthesized span: %#v", span)
	}
}

func TestFunctionExpressionAndNamedArguments(t *testing.T) {
	expr := parseOK(t, "(optional x as number, y) as number => Number.Add(x, y = 2)")
	fn, ok := expr.(*ast.FunctionExpr)
	if !ok || len(fn.Parameters) != 2 {
		t.Fatalf("root = %#v, want function with two parameters", expr)
	}
	if !fn.Parameters[0].Optional || fn.Parameters[0].Type == nil || fn.ReturnType == nil {
		t.Fatalf("function signature was not preserved: %#v", fn)
	}
	call, ok := fn.Body.(*ast.InvokeExpr)
	if !ok || len(call.Arguments) != 2 || call.Arguments[1].Name == nil || call.Arguments[1].Name.Name != "y" {
		t.Fatalf("function body = %#v, want named argument invocation", fn.Body)
	}
}

func TestOptionalFieldSelection(t *testing.T) {
	expr := parseOK(t, "record?[field]")
	field, ok := expr.(*ast.FieldAccessExpr)
	if !ok || !field.Optional || field.Field.Name != "field" {
		t.Fatalf("expression = %#v, want optional field selection", expr)
	}
}

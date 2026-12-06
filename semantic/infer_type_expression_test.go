package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func TestInferTypeExpressionFromExplicitTypeValue(t *testing.T) {
	program, diagnostics := parser.Parse("let x = 1 in x as type (type number)")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	var assertion *ast.AsExpr
	var walk func(ast.Expr)
	walk = func(expr ast.Expr) {
		switch n := expr.(type) {
		case *ast.AsExpr:
			assertion = n
		case *ast.LetExpr:
			walk(n.In)
		case *ast.ParenthesizedExpr:
			walk(n.Expression)
		}
	}
	walk(program.Expression)
	if assertion == nil { t.Fatal("expected as expression") }
	got, ok := result.TypeFor(assertion)
	if !ok { t.Fatal("as expression was not inferred") }
	if got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("assertion type = %s, want number", got.String())
	}
}

func TestInferTypeExpressionKeepsDynamicExpressionUnknown(t *testing.T) {
	program, diagnostics := parser.Parse("let x = 1 in x as type (x)")
	if len(diagnostics) != 0 { t.Fatalf("Parse() diagnostics = %#v", diagnostics) }
	result := InferTypes(program, Resolve(program))
	var assertion *ast.AsExpr
	if let, ok := program.Expression.(*ast.LetExpr); ok {
		assertion, _ = let.In.(*ast.AsExpr)
	}
	if assertion == nil { t.Fatal("expected as expression") }
	got, ok := result.TypeFor(assertion)
	if !ok || got.Kind != TypeUnknown {
		t.Fatalf("dynamic type expression = %s, %v; want unknown", got.String(), ok)
	}
}

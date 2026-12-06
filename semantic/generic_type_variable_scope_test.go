package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/parser"
)

func parseAndInferGenericScopeSource(t *testing.T, source string) (*ast.Program, *TypeInference) {
	t.Helper()
	program, parseDiagnostics := parser.Parse(source)
	if len(parseDiagnostics) != 0 {
		t.Fatalf("parse diagnostics: %+v", parseDiagnostics)
	}
	inference := InferTypes(program, nil)
	if len(inference.Diagnostics) != 0 {
		t.Fatalf("inference diagnostics: %+v", inference.Diagnostics)
	}
	return program, inference
}

func requirePrimitiveExpressionType(t *testing.T, inference *TypeInference, expression ast.Expr, want string) {
	t.Helper()
	got, ok := inference.TypeFor(expression)
	if !ok || got.Kind != TypePrimitive || got.Name != want {
		t.Fatalf("expression type = %v (present=%v), want %s", got, ok, want)
	}
}

// Each invocation owns a fresh substitution environment. A type variable
// named T in one call must not retain evidence from an earlier call.
func TestGenericTypeVariableBindingsAreFreshPerInvocation(t *testing.T) {
	program, inference := parseAndInferGenericScopeSource(t,
		`let identity = (value as typevar T) as typevar T => value in {identity(1), identity("text")}`)
	list, ok := program.Expression.(*ast.LetExpr)
	if !ok {
		t.Fatalf("program expression = %T, want *ast.LetExpr", program.Expression)
	}
	values, ok := list.In.(*ast.ListExpr)
	if !ok || len(values.Items) != 2 {
		t.Fatalf("let body = %T, want two-item list", list.In)
	}
	requirePrimitiveExpressionType(t, inference, values.Items[0], "number")
	requirePrimitiveExpressionType(t, inference, values.Items[1], "text")
}

// Equal variable spellings in different generic function declarations are
// independent binders and must not share substitutions.
func TestGenericTypeVariableBindingsAreIsolatedAcrossFunctions(t *testing.T) {
	program, inference := parseAndInferGenericScopeSource(t,
		`let numberIdentity = (value as typevar T) as typevar T => value, textIdentity = (value as typevar T) as typevar T => value in {numberIdentity(1), textIdentity("text")}`)
	letExpr, ok := program.Expression.(*ast.LetExpr)
	if !ok {
		t.Fatalf("program expression = %T, want *ast.LetExpr", program.Expression)
	}
	values, ok := letExpr.In.(*ast.ListExpr)
	if !ok || len(values.Items) != 2 {
		t.Fatalf("let body = %T, want two-item list", letExpr.In)
	}
	requirePrimitiveExpressionType(t, inference, values.Items[0], "number")
	requirePrimitiveExpressionType(t, inference, values.Items[1], "text")
}

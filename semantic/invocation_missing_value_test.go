package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestBindInvocationArgumentsRejectsMissingValueExpression(t *testing.T) {
	parameters := []FunctionTypeParameter{
		{Name: "value", Type: primitive("number")},
	}
	missingValue := &ast.Argument{}
	bindings, supplied, diagnostics := bindInvocationArguments([]*ast.Argument{missingValue}, parameters)
	if len(bindings) != 0 {
		t.Fatalf("bindings = %+v, want no binding for a missing value expression", bindings)
	}
	if len(supplied) != 1 || supplied[0] {
		t.Fatalf("supplied = %v, want [false]", supplied)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want one invalid-invocation diagnostic", diagnostics)
	}
	if diagnostics[0].Code != DiagnosticInvalidInvocation || diagnostics[0].Severity != SeverityError {
		t.Fatalf("diagnostic = %+v, want invalid-invocation error", diagnostics[0])
	}
}

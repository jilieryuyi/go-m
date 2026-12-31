package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func TestBindInvocationArgumentsUsesFirstDuplicateParameterName(t *testing.T) {
	parameters := []FunctionTypeParameter{
		{Name: "value", Type: primitive("number")},
		{Name: "value", Type: primitive("text")},
	}
	argument := invocationTestArgument("value")
	bindings, supplied, diagnostics := bindInvocationArguments([]*ast.Argument{argument}, parameters)
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected binding diagnostics: %+v", diagnostics)
	}
	if len(bindings) != 1 || bindings[0].parameter != 0 {
		t.Fatalf("bindings = %+v, want first matching parameter index 0", bindings)
	}
	if !supplied[0] || supplied[1] {
		t.Fatalf("supplied = %v, want [true false]", supplied)
	}
}

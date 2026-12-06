package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
)

func invocationTestArgument(name string) *ast.Argument {
	argument := &ast.Argument{Value: &ast.Literal{}}
	if name != "" {
		argument.Name = &ast.Identifier{Name: name}
	}
	return argument
}

func TestBindInvocationArgumentsReportsInvalidBindings(t *testing.T) {
	parameters := []FunctionTypeParameter{
		{Name: "first", Type: UnknownType()},
		{Name: "second", Type: UnknownType()},
	}
	firstNamed := invocationTestArgument("first")
	secondNamed := invocationTestArgument("second")
	duplicateFirst := invocationTestArgument("first")
	unknown := invocationTestArgument("missing")
	excess := invocationTestArgument("")

	bindings, supplied, diagnostics := bindInvocationArguments(
		[]*ast.Argument{
			firstNamed,
			invocationTestArgument(""),
			duplicateFirst,
			unknown,
			secondNamed,
			excess,
			nil,
		},
		parameters,
	)
	if len(bindings) != 2 {
		t.Fatalf("binding count = %d, want 2; bindings=%+v", len(bindings), bindings)
	}
	if bindings[0].argument != firstNamed || bindings[0].parameter != 0 {
		t.Fatalf("first binding = %+v, want first named argument -> parameter 0", bindings[0])
	}
	if bindings[1].parameter != 1 {
		t.Fatalf("second binding parameter = %d, want 1", bindings[1].parameter)
	}
	if len(supplied) != 2 || !supplied[0] || !supplied[1] {
		t.Fatalf("supplied = %v, want [true true]", supplied)
	}
	if len(diagnostics) != 4 {
		t.Fatalf("diagnostic count = %d, want two duplicates, unknown, and excess-argument diagnostics: %+v", len(diagnostics), diagnostics)
	}
	for index, diagnostic := range diagnostics {
		if diagnostic.Code != DiagnosticInvalidInvocation || diagnostic.Severity != SeverityError {
			t.Errorf("diagnostic[%d] = %+v, want invalid-invocation error", index, diagnostic)
		}
	}
}

func TestBindInvocationArgumentsFillsUnboundSlotsAfterNamedArgument(t *testing.T) {
	parameters := []FunctionTypeParameter{
		{Name: "first", Type: UnknownType()},
		{Name: "second", Type: UnknownType()},
		{Name: "third", Type: UnknownType()},
	}
	namedThird := invocationTestArgument("third")
	positional := invocationTestArgument("")
	bindings, supplied, diagnostics := bindInvocationArguments(
		[]*ast.Argument{namedThird, positional}, parameters,
	)
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diagnostics)
	}
	if len(bindings) != 2 || bindings[0].parameter != 2 || bindings[1].parameter != 0 {
		t.Fatalf("bindings = %+v, want parameter order [2, 0]", bindings)
	}
	if supplied[0] != true || supplied[1] || supplied[2] != true {
		t.Fatalf("supplied = %v, want [true false true]", supplied)
	}
}

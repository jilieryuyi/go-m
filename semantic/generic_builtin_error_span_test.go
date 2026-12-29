package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func TestGenericBuiltinErrorSpanRejectsPartialBindings(t *testing.T) {
	argument := &ast.Argument{Value: &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 10, Line: 1, Column: 11},
		End: token.Position{Offset: 15, Line: 1, Column: 16},
	}}}}
	bindings := []invocationArgumentBinding{{argument: argument, parameter: 0}}
	parameters := []FunctionTypeParameter{{Name: "first", Type: UnknownType()}}
	genericErr := &GenericConstraintError{FirstPath: "parameter.first"}

	if _, ok := genericBuiltinErrorSpan(genericErr, bindings, parameters, []Diagnostic{{
		Code: DiagnosticInvalidInvocation,
		Severity: SeverityError,
		Message: "duplicate argument",
	}}); ok {
		t.Fatal("invalid invocation produced a guessed argument source span")
	}
}

func TestGenericBuiltinErrorSpanMapsValidBindings(t *testing.T) {
	argument := &ast.Argument{Value: &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 10, Line: 1, Column: 11},
		End: token.Position{Offset: 15, Line: 1, Column: 16},
	}}}}
	bindings := []invocationArgumentBinding{{argument: argument, parameter: 0}}
	parameters := []FunctionTypeParameter{{Name: "first", Type: UnknownType()}}
	got, ok := genericBuiltinErrorSpan(&GenericConstraintError{FirstPath: "parameter.first"}, bindings, parameters, nil)
	if !ok {
		t.Fatal("valid invocation did not map generic diagnostic to its argument")
	}
	want := argument.GetSpan()
	if got != want {
		t.Fatalf("mapped span = %+v, want %+v", got, want)
	}
}


func TestGenericBuiltinErrorSpanRejectsAmbiguousDottedParameterPaths(t *testing.T) {
	first := &ast.Argument{Value: &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 10}, End: token.Position{Offset: 15},
	}}}}
	second := &ast.Argument{Value: &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 20}, End: token.Position{Offset: 25},
	}}}}
	parameters := []FunctionTypeParameter{
		{Name: "a", Type: UnknownType()},
		{Name: "a.b", Type: UnknownType()},
	}
	bindings := []invocationArgumentBinding{
		{argument: first, parameter: 0},
		{argument: second, parameter: 1},
	}
	got, ok := genericBuiltinErrorSpan(&GenericConstraintError{
		FirstPath: "parameter.a.b.field.Value",
	}, bindings, parameters, nil)
	if ok {
		t.Fatalf("ambiguous evidence path mapped to span %+v", got)
	}
}

func TestGenericBuiltinErrorSpanMapsUniqueDottedParameterPath(t *testing.T) {
	argument := &ast.Argument{Value: &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 20}, End: token.Position{Offset: 25},
	}}}}
	parameters := []FunctionTypeParameter{{Name: "a.b", Type: UnknownType()}}
	bindings := []invocationArgumentBinding{{argument: argument, parameter: 0}}
	got, ok := genericBuiltinErrorSpan(&GenericConstraintError{
		FirstPath: "parameter.a.b.field.Value",
	}, bindings, parameters, nil)
	if !ok {
		t.Fatal("unique dotted parameter path did not map to its argument")
	}
	if want := argument.GetSpan(); got != want {
		t.Fatalf("mapped span = %+v, want %+v", got, want)
	}
}

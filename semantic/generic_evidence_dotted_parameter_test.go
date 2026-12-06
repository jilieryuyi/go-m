package semantic

import (
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func TestGenericEvidenceParameterNameSupportsDottedIdentifiers(t *testing.T) {
	got, ok := genericEvidenceParameterName(
		"parameter.a.b.field.Value",
		"a", "a.b",
	)
	if !ok || got != "a.b" {
		t.Fatalf("genericEvidenceParameterName() = (%q, %v), want (a.b, true)", got, ok)
	}

	got, ok = genericEvidenceParameterName("parameter.a.field.Value", "a", "a.b")
	if !ok || got != "a" {
		t.Fatalf("prefix parameter match = (%q, %v), want (a, true)", got, ok)
	}

	if _, ok := genericEvidenceParameterName("parameter.a.b.field.Value", "a", "a.b"); ok {
		t.Fatal("ambiguous parameter/field paths must not be attributed to either argument")
	}

	if _, ok := genericEvidenceParameterName("parameter.a-b.field.Value", "a", "a.b"); ok {
		t.Fatal("unrelated parameter names must not match an evidence path")
	}
}

func TestGenericSignatureInvocationLocationsSupportDottedParameterNames(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "a.b", Type: variable},
				{Name: "second", Type: variable},
			},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "a.b", Type: primitive("number")},
			{Name: "second", Type: primitive("text")},
		},
		Return: typePointer(primitive("number")),
	}
	firstValue := &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 10, Line: 1, Column: 11},
		End: token.Position{Offset: 11, Line: 1, Column: 12},
	}}, Kind: token.Number, Value: "1"}
	secondValue := &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 22, Line: 1, Column: 23},
		End: token.Position{Offset: 25, Line: 1, Column: 26},
	}}, Kind: token.Text, Value: "text"}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{
		{Name: &ast.Identifier{Name: "a.b"}, Value: firstValue},
		{Name: &ast.Identifier{Name: "second"}, Value: secondValue},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "dotted-name.m")
	conflict, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	found := false
	for _, evidence := range conflict.Evidence {
		if evidence.SourcePath != "parameter.a.b" {
			continue
		}
		found = true
		if evidence.Location == nil || evidence.Location.File != "dotted-name.m" ||
			evidence.Location.Start != 10 || evidence.Location.End != 11 {
			t.Fatalf("dotted parameter evidence location = %+v, want first argument span", evidence.Location)
		}
	}
	if !found {
		t.Fatalf("missing evidence for dotted parameter name: %+v", conflict.Evidence)
	}
}


func TestGenericSignatureDoesNotMapEvidenceForInvalidInvocation(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "first", Type: variable},
				{Name: "second", Type: variable},
			},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: primitive("number")},
			{Name: "second", Type: primitive("text")},
		},
		Return: typePointer(primitive("number")),
	}
	firstValue := &ast.Literal{Kind: token.Number, Value: "1"}
	secondValue := &ast.Literal{Kind: token.Text, Value: "text"}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{
		{Name: &ast.Identifier{Name: "first"}, Value: firstValue},
		{Name: &ast.Identifier{Name: "first"}, Value: secondValue},
		{Name: &ast.Identifier{Name: "second"}, Value: secondValue},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "invalid-call.m")
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	if constraintErr.Location != nil {
		t.Fatalf("invalid invocation received a guessed primary location: %+v", constraintErr.Location)
	}
	for _, evidence := range constraintErr.Evidence {
		if evidence.Location != nil {
			t.Fatalf("invalid invocation evidence received a guessed location: %+v", evidence.Location)
		}
	}
	if len(constraintErr.Related) != 0 {
		t.Fatalf("invalid invocation received guessed related locations: %+v", constraintErr.Related)
	}
}


func TestGenericSignatureDoesNotMapEvidenceForOtherInvalidInvocations(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "first", Type: variable},
				{Name: "second", Type: variable},
			},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "first", Type: primitive("number")},
			{Name: "second", Type: primitive("text")},
		},
		Return: typePointer(primitive("number")),
	}
	value := &ast.Literal{Kind: token.Number, Value: "1"}
	cases := []struct {
		name string
		arguments []*ast.Argument
	}{
		{
			name: "unknown named argument",
			arguments: []*ast.Argument{{Name: &ast.Identifier{Name: "missing"}, Value: value}},
		},
		{
			name: "excess positional argument",
			arguments: []*ast.Argument{{Value: value}, {Value: value}, {Value: value}},
		},
		{
			name: "missing argument value",
			arguments: []*ast.Argument{{Name: &ast.Identifier{Name: "first"}}},
		},
		{
			name: "nil argument node shifts positional binding",
			arguments: []*ast.Argument{nil, {Value: value}},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			invocation := &ast.InvokeExpr{Arguments: test.arguments}
			_, _, err := signature.InstantiateFromAST(actual, invocation, "invalid-call.m")
			constraintErr, ok := err.(*GenericConstraintError)
			if !ok {
				t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
			}
			if constraintErr.Location != nil || len(constraintErr.Related) != 0 {
				t.Fatalf("invalid invocation received guessed diagnostic locations: location=%+v related=%+v", constraintErr.Location, constraintErr.Related)
			}
			for _, evidence := range constraintErr.Evidence {
				if evidence.Location != nil {
					t.Fatalf("invalid invocation evidence received guessed location: %+v", evidence.Location)
				}
			}
		})
	}
}

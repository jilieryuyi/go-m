package semantic

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func genericInvocationLiteral(start, end int) ast.Expr {
	return &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: start, Line: 1, Column: start + 1},
		End: token.Position{Offset: end, Line: 1, Column: end + 1},
	}}, Kind: token.Identifier, Value: "value"}
}

func TestGenericSignatureInstantiateFromASTReportsBothConflictingArguments(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{
				{Name: "left", Type: variable},
				{Name: "right", Type: variable},
			},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "left", Type: primitive("number")},
			{Name: "right", Type: primitive("text")},
		},
		Return: typePointer(primitive("number")),
	}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{
		{Value: genericInvocationLiteral(10, 15)},
		{Value: genericInvocationLiteral(30, 38)},
	}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "two-arguments.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	if conflict.Location == nil || conflict.Location.Start != 10 || conflict.Location.End != 15 {
		t.Fatalf("primary location = %+v, want first argument span [10,15]", conflict.Location)
	}
	foundSecond := false
	for _, related := range conflict.Related {
		if related.Location.File == "two-arguments.m" &&
			related.Location.Start == 30 && related.Location.End == 38 {
			foundSecond = true
			if related.Message != "conflicting generic constraint evidence from parameter.right" {
				t.Fatalf("related message = %q, want right-argument provenance", related.Message)
			}
		}
	}
	if !foundSecond {
		t.Fatalf("second conflicting argument location missing from related information: %+v", conflict.Related)
	}
}

func TestGenericSignatureInstantiateFromASTDeduplicatesSharedArgumentSpans(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	record := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: variable},
		{Name: "right", Type: variable},
	}}
	actualRecord := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: primitive("number")},
		{Name: "right", Type: primitive("text")},
	}}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "payload", Type: record}},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "payload", Type: actualRecord}},
		Return: typePointer(primitive("number")),
	}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{{Value: genericInvocationLiteral(10, 20)}}}
	_, _, err := signature.InstantiateFromAST(actual, invocation, "one-argument.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	if len(conflict.Related) != 0 {
		t.Fatalf("related locations = %+v, want no duplicate span for one argument", conflict.Related)
	}
}

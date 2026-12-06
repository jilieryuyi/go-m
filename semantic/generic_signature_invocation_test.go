package semantic

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/ast"
	"github.com/jilieryuyi/go-m/token"
)

func TestGenericSignatureInstantiateFromASTMapsNestedEvidenceToOwningArgument(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	expectedRecord := Type{Kind: TypeRecord, Fields: []TypeField{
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
			Parameters: []FunctionTypeParameter{{Name: "payload", Type: expectedRecord}},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "payload", Type: actualRecord}},
		Return: typePointer(primitive("number")),
	}
	argument := &ast.Literal{Base: ast.Base{Range: ast.Span{
		Start: token.Position{Offset: 31, Line: 3, Column: 8},
		End: token.Position{Offset: 52, Line: 3, Column: 29},
	}}, Kind: token.Identifier, Value: "payloadValue"}
	invocation := &ast.InvokeExpr{Arguments: []*ast.Argument{{Value: argument}}}

	_, _, err := signature.InstantiateFromAST(actual, invocation, "nested-call.m")
	var conflict *GenericConstraintError
	if !errors.As(err, &conflict) {
		t.Fatalf("InstantiateFromAST() error = %v, want GenericConstraintError", err)
	}
	if len(conflict.Evidence) < 2 {
		t.Fatalf("evidence count = %d, want at least two nested field constraints: %+v", len(conflict.Evidence), conflict.Evidence)
	}
	seen := map[string]bool{}
	for _, evidence := range conflict.Evidence {
		if evidence.SourcePath != "parameter.payload.field.left" &&
			evidence.SourcePath != "parameter.payload.field.right" {
			continue
		}
		seen[evidence.SourcePath] = true
		if evidence.Location == nil {
			t.Fatalf("nested evidence %q has no source location", evidence.SourcePath)
		}
		if evidence.Location.File != "nested-call.m" ||
			evidence.Location.Start != 31 || evidence.Location.End != 52 {
			t.Fatalf("nested evidence %q location = %+v, want the owning payload argument span", evidence.SourcePath, evidence.Location)
		}
	}
	if !seen["parameter.payload.field.left"] || !seen["parameter.payload.field.right"] {
		t.Fatalf("nested field evidence missing: seen=%v evidence=%+v", seen, conflict.Evidence)
	}
}

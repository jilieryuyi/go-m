package semantic

import (
	"errors"
	"testing"
)

func TestGenericSignatureStructuralBoundShapeErrorKeepsDeclarationLocations(t *testing.T) {
	tVar := Type{Kind: TypeVariable, Name: "T"}
	uVar := Type{Kind: TypeVariable, Name: "U"}
	listU := Type{Kind: TypeList, Item: typePointer(uVar)}
	boundLocation := &SourceSpan{File: "sample.m", Start: 20, End: 34, StartLine: 2, StartColumn: 10, EndLine: 2, EndColumn: 24}
	binderLocation := &SourceSpan{File: "sample.m", Start: 10, End: 11, StartLine: 2, StartColumn: 1, EndLine: 2, EndColumn: 2}
	signature := GenericSignature{
		Parameters: []GenericParameter{
			{Name: "T", UpperBound: &listU, Location: binderLocation, UpperBoundLocation: boundLocation},
			{Name: "U"},
		},
		Function: genericTestPairFunction(tVar, uVar, tVar),
	}
	actual := genericTestPairFunction(primitive("number"), primitive("text"), primitive("number"))

	_, _, err := signature.Instantiate(actual)
	var signatureErr *GenericSignatureError
	if !errors.As(err, &signatureErr) {
		t.Fatalf("Instantiate() error = %v, want GenericSignatureError", err)
	}
	if signatureErr.Code != GenericDiagnosticShapeMismatch {
		t.Fatalf("diagnostic code = %q, want %q", signatureErr.Code, GenericDiagnosticShapeMismatch)
	}
	if signatureErr.Location == nil || *signatureErr.Location != *boundLocation {
		t.Fatalf("diagnostic location = %+v, want bound declaration %+v", signatureErr.Location, boundLocation)
	}
	if len(signatureErr.Related) != 1 || signatureErr.Related[0].Location != *binderLocation {
		t.Fatalf("related locations = %+v, want generic binder declaration %+v", signatureErr.Related, binderLocation)
	}
}

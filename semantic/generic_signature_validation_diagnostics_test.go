package semantic

import (
	"strings"
	"testing"
)

func TestGenericSignatureValidateReportsEmptyBinderLocation(t *testing.T) {
	location := &SourceSpan{File:"signature.m", Start:3, End:7, StartLine:1, StartColumn:4, EndLine:1, EndColumn:8}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"", Location:location}},
		Function: Type{Kind:TypeFunction, Return:typePointer(primitive("number"))},
	}
	err := signature.Validate()
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Validate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInvalidSignature || got.Path != "parameters[0].name" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
	if got.Location == nil || *got.Location != *location {
		t.Fatalf("diagnostic location = %+v, want %+v", got.Location, location)
	}
}

func TestGenericSignatureValidateReportsBothDuplicateBinderLocations(t *testing.T) {
	first := &SourceSpan{File:"signature.m", Start:1, End:2, StartLine:1, StartColumn:2, EndLine:1, EndColumn:3}
	second := &SourceSpan{File:"signature.m", Start:8, End:9, StartLine:1, StartColumn:9, EndLine:1, EndColumn:10}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T", Location:first}, {Name:"T", Location:second}},
		Function: Type{Kind:TypeFunction, Return:typePointer(Type{Kind:TypeVariable, Name:"T"})},
	}
	err := signature.Validate()
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Validate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInvalidSignature || got.Path != "parameters[1].name" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
	if got.Location == nil || *got.Location != *second {
		t.Fatalf("primary location = %+v, want duplicate declaration %+v", got.Location, second)
	}
	if len(got.Related) != 1 || got.Related[0].Location != *first {
		t.Fatalf("related locations = %+v, want first declaration %+v", got.Related, first)
	}
}

func TestGenericSignatureValidateReportsUnboundBoundVariableLocation(t *testing.T) {
	boundLocation := &SourceSpan{File:"signature.m", Start:12, End:18, StartLine:2, StartColumn:3, EndLine:2, EndColumn:9}
	binderLocation := &SourceSpan{File:"signature.m", Start:4, End:5, StartLine:1, StartColumn:5, EndLine:1, EndColumn:6}
	unknown := Type{Kind:TypeVariable, Name:"Missing"}
	bound := Type{Kind:TypeList, Item:typePointer(unknown)}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T", Location:binderLocation, LowerBound:&bound, LowerBoundLocation:boundLocation}},
		Function: Type{Kind:TypeFunction, Return:typePointer(Type{Kind:TypeVariable, Name:"T"})},
	}
	err := signature.Validate()
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Validate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInvalidSignature || got.Path != "parameters.T.lowerBound" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
	if got.Location == nil || *got.Location != *boundLocation {
		t.Fatalf("primary location = %+v, want bound location %+v", got.Location, boundLocation)
	}
	if len(got.Related) != 1 || got.Related[0].Location != *binderLocation {
		t.Fatalf("related locations = %+v, want binder location %+v", got.Related, binderLocation)
	}
}

func TestGenericSignatureValidateReportsBothIncompatibleBoundLocations(t *testing.T) {
	lowerLocation := &SourceSpan{File:"signature.m", Start:10, End:15, StartLine:2, StartColumn:1, EndLine:2, EndColumn:6}
	upperLocation := &SourceSpan{File:"signature.m", Start:20, End:25, StartLine:2, StartColumn:11, EndLine:2, EndColumn:16}
	binderLocation := &SourceSpan{File:"signature.m", Start:1, End:2, StartLine:1, StartColumn:2, EndLine:1, EndColumn:3}
	lower, upper := primitive("text"), primitive("number")
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T", LowerBound:&lower, UpperBound:&upper, Location:binderLocation, LowerBoundLocation:lowerLocation, UpperBoundLocation:upperLocation}},
		Function: Type{Kind:TypeFunction, Return:typePointer(Type{Kind:TypeVariable, Name:"T"})},
	}
	err := signature.Validate()
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Validate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticBoundViolation || got.Path != "parameters.T.bounds" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
	if got.Location == nil || *got.Location != *lowerLocation {
		t.Fatalf("primary location = %+v, want lower bound %+v", got.Location, lowerLocation)
	}
	foundUpper, foundBinder := false, false
	for _, related := range got.Related {
		foundUpper = foundUpper || related.Location == *upperLocation
		foundBinder = foundBinder || related.Location == *binderLocation
	}
	if !foundUpper || !foundBinder {
		t.Fatalf("related locations = %+v, want upper bound and binder spans", got.Related)
	}
}

func TestGenericSignatureInstantiateReportsNonFunctionShapeCodeAndPath(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T"}},
		Function: Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:variable}}, Return:typePointer(variable)},
	}
	_, _, err := signature.InstantiateCached(primitive("number"), nil)
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("InstantiateCached() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInvalidSignature || got.Path != "function" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
}

func TestGenericSignatureInstantiateReportsRecursiveActualShapeCodeAndPath(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T"}},
		Function: Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:variable}}, Return:typePointer(variable)},
	}
	recursive := Type{Kind:TypeList}
	recursive.Item = &recursive
	actual := Type{Kind:TypeFunction, Parameters:[]FunctionTypeParameter{{Name:"value", Type:recursive}}, Return:typePointer(primitive("number"))}
	_, _, err := signature.InstantiateCached(actual, nil)
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("InstantiateCached() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInvalidSignature || got.Path != "actual" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
}

func TestGenericSignatureInstantiateRejectsEmptyAndDuplicateFormalNames(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	cases := []struct {
		name       string
		parameters []FunctionTypeParameter
		wantPath   string
		wantReason string
	}{
		{
			name:       "empty formal name",
			parameters: []FunctionTypeParameter{{Name: "", Type: variable}},
			wantPath:   "function.parameters[0].name",
			wantReason: "empty function parameter name",
		},
		{
			name: "duplicate formal name",
			parameters: []FunctionTypeParameter{
				{Name: "value", Type: variable},
				{Name: "value", Type: variable},
			},
			wantPath:   "function.parameters[1].name",
			wantReason: "duplicate function parameter",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			signature := GenericSignature{
				Parameters: []GenericParameter{{Name: "T"}},
				Function: Type{Kind: TypeFunction, Parameters: test.parameters, Return: typePointer(variable)},
			}
			_, _, err := signature.Instantiate(Type{Kind: TypeFunction, Parameters: test.parameters, Return: typePointer(primitive("number"))})
			got, ok := err.(*GenericSignatureError)
			if !ok {
				t.Fatalf("Instantiate() error = %T %v, want *GenericSignatureError", err, err)
			}
			if got.Code != GenericDiagnosticInvalidSignature || got.Path != test.wantPath || !strings.Contains(got.Reason, test.wantReason) {
				t.Fatalf("diagnostic = %#v, want invalid signature at %q containing %q", got, test.wantPath, test.wantReason)
			}
		})
	}
}

func TestGenericSignatureAllowsDistinctDottedFormalNames(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name: "T"}},
		Function: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
			{Name: "a.b", Type: variable},
			{Name: "a", Type: variable},
		}, Return: typePointer(variable)},
	}
	actual := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "a.b", Type: primitive("number")},
		{Name: "a", Type: primitive("number")},
	}, Return: typePointer(primitive("number"))}
	if _, _, err := signature.Instantiate(actual); err != nil {
		t.Fatalf("distinct dotted formal names should be valid: %v", err)
	}
}

func TestGenericSignatureValidateRejectsEmptyAndDuplicateFormalNames(t *testing.T) {
	variable := Type{Kind: TypeVariable, Name: "T"}
	cases := []struct {
		name       string
		parameters []FunctionTypeParameter
		wantPath   string
		wantReason string
	}{
		{
			name:       "empty formal name",
			parameters: []FunctionTypeParameter{{Name: "", Type: variable}},
			wantPath:   "function.parameters[0].name",
			wantReason: "empty function parameter name",
		},
		{
			name: "duplicate formal name",
			parameters: []FunctionTypeParameter{
				{Name: "value", Type: variable},
				{Name: "value", Type: variable},
			},
			wantPath:   "function.parameters[1].name",
			wantReason: "duplicate function parameter",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			signature := GenericSignature{
				Parameters: []GenericParameter{{Name: "T"}},
				Function: Type{Kind: TypeFunction, Parameters: test.parameters, Return: typePointer(variable)},
			}
			err := signature.Validate()
			got, ok := err.(*GenericSignatureError)
			if !ok {
				t.Fatalf("Validate() error = %T %v, want *GenericSignatureError", err, err)
			}
			if got.Code != GenericDiagnosticInvalidSignature || got.Path != test.wantPath || !strings.Contains(got.Reason, test.wantReason) {
				t.Fatalf("diagnostic = %#v, want invalid signature at %q containing %q", got, test.wantPath, test.wantReason)
			}
		})
	}
}

package semantic

import "testing"

func TestGenericSignatureInstantiateUninferredBinderHasStructuredDiagnostic(t *testing.T) {
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T"}},
		Function: Type{Kind:TypeFunction,
			Parameters: []FunctionTypeParameter{{Name:"value", Type:primitive("number")}},
			Return: typePointer(primitive("number")),
		},
	}
	actual := Type{Kind:TypeFunction,
		Parameters: []FunctionTypeParameter{{Name:"value", Type:primitive("number")}},
		Return: typePointer(primitive("number")),
	}
	_, _, err := signature.Instantiate(actual)
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Instantiate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticInferenceFailure || got.Path != "parameters.T" {
		t.Fatalf("diagnostic code/path = %q/%q, want inference failure at parameters.T", got.Code, got.Path)
	}
}

func TestGenericSignatureInstantiateIncompatibleFunctionShapeHasStructuredDiagnostic(t *testing.T) {
	variable := Type{Kind:TypeVariable, Name:"T"}
	signature := GenericSignature{
		Parameters: []GenericParameter{{Name:"T"}},
		Function: Type{Kind:TypeFunction,
			Parameters: []FunctionTypeParameter{{Name:"value", Type:variable}},
			Return: typePointer(variable),
		},
	}
	actual := Type{Kind:TypeFunction,
		Parameters: []FunctionTypeParameter{{Name:"value", Type:primitive("number"), Optional:true}},
		Return: typePointer(primitive("number")),
	}
	_, _, err := signature.Instantiate(actual)
	got, ok := err.(*GenericSignatureError)
	if !ok { t.Fatalf("Instantiate() error = %T %v, want *GenericSignatureError", err, err) }
	if got.Code != GenericDiagnosticShapeMismatch || got.Path != "function.callback.value.optional" {
		t.Fatalf("diagnostic code/path = %q/%q", got.Code, got.Path)
	}
}

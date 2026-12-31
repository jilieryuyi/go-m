package semantic

import "testing"

func TestFunctionTypeCompatibilityIgnoresParameterNames(t *testing.T) {
	source := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "actualName", Type: AnyType()},
			{Name: "actualOptional", Type: primitive("text"), Optional: true},
		},
		Return: typePointer(primitive("number")),
	}
	target := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "contractName", Type: primitive("number")},
			{Name: "contractOptional", Type: primitive("text"), Optional: true},
		},
		Return: typePointer(AnyType()),
	}

	if !IsAssignable(source, target) {
		t.Fatal("function compatibility must ignore formal parameter names while preserving variance and optionality")
	}
}

func TestFunctionTypeCompatibilityStillChecksParameterContract(t *testing.T) {
	base := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "actual", Type: AnyType()}},
		Return: typePointer(primitive("number")),
	}
	differentArity := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "expected", Type: primitive("number")},
			{Name: "extra", Type: primitive("text"), Optional: true},
		},
		Return: typePointer(AnyType()),
	}
	if IsAssignable(base, differentArity) {
		t.Fatal("function types with different parameter counts must remain incompatible")
	}

	requiredSource := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "actual", Type: AnyType()}},
		Return: typePointer(primitive("number")),
	}
	optionalTarget := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "expected", Type: primitive("number"), Optional: true}},
		Return: typePointer(AnyType()),
	}
	if IsAssignable(requiredSource, optionalTarget) {
		t.Fatal("a required source parameter cannot satisfy an optional target parameter")
	}
}

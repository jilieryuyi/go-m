package semantic

import "testing"

func TestEqualTypesUsesStructuralContracts(t *testing.T) {
	number := Type{Kind: TypePrimitive, Name: "number"}
	text := Type{Kind: TypePrimitive, Name: "text"}
	left := Type{
		Kind: TypeRecord,
		Fields: []TypeField{
			{Name: "id", Type: number},
			{Name: "label", Type: text, Optional: true},
		},
	}
	reordered := Type{
		Kind: TypeRecord,
		Fields: []TypeField{
			{Name: "label", Type: text, Optional: true},
			{Name: "id", Type: number},
		},
	}
	if !EqualTypes(left, reordered) {
		t.Fatal("record type equality must ignore field declaration order")
	}
	reordered.Fields[0].Optional = false
	if EqualTypes(left, reordered) {
		t.Fatal("record type equality must preserve field optionality")
	}
}

func TestEqualTypesIgnoresFunctionParameterNames(t *testing.T) {
	number := Type{Kind: TypePrimitive, Name: "number"}
	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
		Return: &number,
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: number}},
		Return: &number,
	}
	if !EqualTypes(left, right) {
		t.Fatal("function parameter names must not affect structural type equality")
	}
	right.Parameters[0].Optional = true
	if EqualTypes(left, right) {
		t.Fatal("function parameter optionality must affect structural type equality")
	}
}

func TestEqualTypesDoesNotConfuseAssignabilityWithEquality(t *testing.T) {
	if EqualTypes(AnyType(), UnknownType()) {
		t.Fatal("any and unknown are assignability-compatible but not equal types")
	}
	if EqualTypes(NeverType(), AnyType()) {
		t.Fatal("never and any are not equal types")
	}
}

func TestEqualTypesHandlesRecursiveTypes(t *testing.T) {
	left := &Type{Kind: TypeList}
	right := &Type{Kind: TypeList}
	left.Item = left
	right.Item = right
	if !EqualTypes(*left, *right) {
		t.Fatal("isomorphic recursive types should compare equal")
	}
	other := &Type{Kind: TypePrimitive, Name: "text"}
	right.Item = other
	if EqualTypes(*left, *right) {
		t.Fatal("different recursive type graphs must not compare equal")
	}
}

func TestEqualTypesRejectsDuplicateRecordFields(t *testing.T) {
	number := Type{Kind: TypePrimitive, Name: "number"}
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "id", Type: number},
	}}
	valid := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: number},
		{Name: "other", Type: number},
	}}
	if EqualTypes(left, valid) {
		t.Fatal("record types with duplicate left-side fields must not compare equal")
	}
	if EqualTypes(valid, left) {
		t.Fatal("record types with duplicate right-side fields must not compare equal")
	}
}


func TestTypesEqualMatchesFingerprintForOptionalParameterDomains(t *testing.T) {
	number := primitive("number")
	nullableNumber := NullableType(number)
	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return: typePointer(primitive("logical")),
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: nullableNumber, Optional: true}},
		Return: typePointer(primitive("logical")),
	}

	if !TypesEqual(left, right) {
		t.Fatal("optional number and optional nullable number have the same effective argument domain")
	}
	if string(encodeTypeFingerprint(left)) != string(encodeTypeFingerprint(right)) {
		t.Fatal("structurally equal optional parameter domains must have identical fingerprints")
	}
	cache := NewGenericInstantiationCache()
	cache.Store(left, nil, primitive("text"))
	if got, ok := cache.Get(right, nil); !ok || got.Name != "text" {
		t.Fatalf("equivalent optional parameter signature missed cache: got %#v, hit=%v", got, ok)
	}
}


func TestEqualTypesDelegatesToTypesEqualForOptionalParameterDomains(t *testing.T) {
	number := primitive("number")
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: number, Optional: true},
	}}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "input", Type: NullableType(number), Optional: true},
	}}
	if !TypesEqual(left, right) || !EqualTypes(left, right) {
		t.Fatal("all public structural equality entry points must agree on optional parameter domains")
	}
}

func TestFunctionAssignabilityUsesEffectiveOptionalParameterDomains(t *testing.T) {
	number := primitive("number")
	optionalNumber := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: number, Optional: true},
	}}
	optionalNullableNumber := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "input", Type: NullableType(number), Optional: true},
	}}
	if !IsAssignable(optionalNumber, optionalNullableNumber) || !IsAssignable(optionalNullableNumber, optionalNumber) {
		t.Fatal("optional number and optional nullable number function parameters should have equivalent domains")
	}
	requiredNumber := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "required", Type: number}}}
	if IsAssignable(requiredNumber, optionalNumber) {
		t.Fatal("a function that requires an argument must not satisfy an optional-argument contract")
	}
}


func TestIsAssignableAndTypesEqualHandleDeeplyNestedTypes(t *testing.T) {
	const depth = 20000
	left := primitive("number")
	right := primitive("number")
	for index := 0; index < depth; index++ {
		leftChild := left
		rightChild := right
		left = Type{Kind: TypeList, Item: &leftChild}
		right = Type{Kind: TypeList, Item: &rightChild}
	}
	if !TypesEqual(left, right) {
		t.Fatal("deeply nested equivalent types should compare equal")
	}
	if !IsAssignable(left, right) {
		t.Fatal("deeply nested equivalent types should be assignable")
	}
	right.Item = typePointer(primitive("text"))
	if TypesEqual(left, right) {
		t.Fatal("deeply nested types with different leaves should not compare equal")
	}
	if IsAssignable(left, right) {
		t.Fatal("deeply nested types with incompatible leaves should not be assignable")
	}
}

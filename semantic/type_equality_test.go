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

package semantic

import (
	"reflect"
	"testing"
)

func TestFunctionParameterRecordIntersectionIsCanonicalAcrossOperandOrder(t *testing.T) {
	number := primitive("number")
	leftNested := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "zeta", Type: primitive("logical")},
		{Name: "id", Type: NullableType(number)},
	}}
	rightNested := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "name", Type: primitive("text"), Optional: true},
		{Name: "id", Type: number},
	}}
	left := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "z", Type: leftNested},
		{Name: "a", Type: primitive("text"), Optional: true},
	}}
	right := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "m", Type: primitive("logical")},
		{Name: "z", Type: rightNested},
	}}

	forward, ok := narrowerFunctionParameterType(left, right)
	if !ok {
		t.Fatal("forward intersection unexpectedly failed")
	}
	reverse, ok := narrowerFunctionParameterType(right, left)
	if !ok {
		t.Fatal("reverse intersection unexpectedly failed")
	}
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatalf("intersection depends on operand order:\nforward: %#v\nreverse: %#v", forward, reverse)
	}

	if got := []string{forward.Fields[0].Name, forward.Fields[1].Name, forward.Fields[2].Name}; !reflect.DeepEqual(got, []string{"a", "m", "z"}) {
		t.Fatalf("top-level field order = %v, want [a m z]", got)
	}
	nested, ok := findTypeField(forward.Fields[2].Type.Fields, "id")
	if !ok || nested.Type.String() != "number" || nested.Optional {
		t.Fatalf("nested id intersection = %+v (exists=%v), want required number", nested, ok)
	}
	nestedNames := []string{forward.Fields[2].Type.Fields[0].Name, forward.Fields[2].Type.Fields[1].Name, forward.Fields[2].Type.Fields[2].Name}
	if !reflect.DeepEqual(nestedNames, []string{"id", "name", "zeta"}) {
		t.Fatalf("nested field order = %v, want [id name zeta]", nestedNames)
	}
}

func TestMergedFunctionParameterRecordIntersectionIsCanonical(t *testing.T) {
	left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{
		Name: "value",
		Type: Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
			{Name: "z", Type: primitive("number")},
			{Name: "a", Type: primitive("text"), Optional: true},
		}},
	}}, Return: typePointer(primitive("number"))}
	right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{
		Name: "value",
		Type: Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
			{Name: "m", Type: primitive("logical")},
			{Name: "z", Type: primitive("number")},
		}},
	}}, Return: typePointer(primitive("number"))}

	forward, reverse := MergeTypes(left, right), MergeTypes(right, left)
	if forward.Kind != TypeFunction || reverse.Kind != TypeFunction {
		t.Fatalf("merged types = %s / %s, want functions", forward.String(), reverse.String())
	}
	if !reflect.DeepEqual(forward.Parameters[0].Type, reverse.Parameters[0].Type) {
		t.Fatalf("merged parameter depends on operand order:\nforward: %s\nreverse: %s", forward.Parameters[0].Type.String(), reverse.Parameters[0].Type.String())
	}
}

package semantic

import "testing"

func TestIsAssignableHandlesRecursiveListTypes(t *testing.T) {
	left := Type{Kind: TypeList}
	right := Type{Kind: TypeList}
	left.Item = &left
	right.Item = &right

	if !IsAssignable(left, right) {
		t.Fatal("equivalent recursive list types should be assignable")
	}
	if IsAssignable(left, primitive("number")) {
		t.Fatal("recursive list should not be assignable to a primitive")
	}
}

func TestIsAssignableHandlesRecursiveRecordTypes(t *testing.T) {
	left := Type{Kind: TypeRecord}
	right := Type{Kind: TypeRecord}
	left.Fields = []TypeField{{Name: "next", Type: Type{Kind: TypeList, Item: &left}}}
	right.Fields = []TypeField{{Name: "next", Type: Type{Kind: TypeList, Item: &right}}}

	if !IsAssignable(left, right) {
		t.Fatal("equivalent recursive record types should be assignable")
	}

	different := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("text")}}}
	if IsAssignable(left, different) {
		t.Fatal("recursive record should not satisfy an incompatible record shape")
	}
}

func TestIsAssignableHandlesRecursiveFunctionReturnTypes(t *testing.T) {
	left := Type{Kind: TypeFunction}
	right := Type{Kind: TypeFunction}
	left.Return = &left
	right.Return = &right

	if !IsAssignable(left, right) {
		t.Fatal("equivalent recursive function types should be assignable")
	}
}

func TestIsAssignableHandlesRecursiveFunctionParameterTypes(t *testing.T) {
	left := Type{Kind:TypeFunction}
	right := Type{Kind:TypeFunction}
	left.Parameters = []FunctionTypeParameter{{Name:"x", Type:Type{Kind:TypeList, Item:&left}}}
	right.Parameters = []FunctionTypeParameter{{Name:"y", Type:Type{Kind:TypeList, Item:&right}}}
	if !IsAssignable(left, right) { t.Fatal("equivalent recursive function parameter types should be assignable") }
}

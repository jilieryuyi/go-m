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


func TestIsAssignableHandlesDeeplyNestedTypes(t *testing.T) {
	const depth = 20000
	source := primitive("number")
	target := primitive("number")
	for index := 0; index < depth; index++ {
		sourceChild := source
		targetChild := target
		source = Type{Kind: TypeList, Item: &sourceChild}
		target = Type{Kind: TypeList, Item: &targetChild}
	}
	if !IsAssignable(source, target) {
		t.Fatal("equivalent deeply nested list types should be assignable")
	}
	target.Item = typePointer(primitive("text"))
	if IsAssignable(source, target) {
		t.Fatal("deeply nested list with incompatible leaf should not be assignable")
	}
}

func TestIsAssignablePreservesFunctionVarianceAndOptionalDomains(t *testing.T) {
	numberOrNull := Type{Kind: TypeNullable, Item: typePointer(primitive("number"))}
	source := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: numberOrNull},
	}, Return: typePointer(primitive("number"))}
	target := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "renamed", Type: primitive("number")},
	}, Return: typePointer(primitive("number"))}
	if !IsAssignable(source, target) {
		t.Fatal("source accepting a wider argument domain should satisfy target")
	}
	if IsAssignable(target, source) {
		t.Fatal("narrower source argument domain should not satisfy wider target")
	}
}

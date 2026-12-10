package semantic

import (
    "reflect"
    "testing"
)

func mergeAlgebraTypes() []Type {
    number := primitive("number")
    textType := primitive("text")
    logical := primitive("logical")
    recordA := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "a", Type: number}}}
    recordB := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "b", Type: textType}}}
    tableA := Type{Kind: TypeTable, Row: typePointer(recordA)}
    tableB := Type{Kind: TypeTable, Row: typePointer(recordB)}
    functionA := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: number}}, Return: typePointer(textType)}
    functionB := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "y", Type: AnyType()}}, Return: typePointer(logical)}
    return []Type{NeverType(), Type{Kind: TypeNull}, number, textType, logical, NullableType(number), NullableType(textType), Type{Kind: TypeList, Item: typePointer(number)}, Type{Kind: TypeList, Item: typePointer(textType)}, recordA, recordB, tableA, tableB, functionA, functionB}
}

func TestMergeTypesCommutativeForConcreteTypeShapes(t *testing.T) {
    types := mergeAlgebraTypes()
    for i, left := range types {
        for j, right := range types {
            forward, reverse := MergeTypes(left, right), MergeTypes(right, left)
            if !reflect.DeepEqual(forward, reverse) {
                t.Errorf("commutativity failed for [%d] %s and [%d] %s: forward=%s reverse=%s", i, left.String(), j, right.String(), forward.String(), reverse.String())
            }
        }
    }
}

func TestMergeTypesIdempotentForConcreteTypeShapes(t *testing.T) {
    for index, typ := range mergeAlgebraTypes() {
        merged := MergeTypes(typ, typ)
        if !reflect.DeepEqual(merged, typ) {
            t.Errorf("idempotence failed for [%d] %s: got %#v", index, typ.String(), merged)
        }
    }
}

func TestMergeTypesAssociativeForConcreteTypeShapes(t *testing.T) {
    types := mergeAlgebraTypes()
    for i, first := range types {
        for j, second := range types {
            for k, third := range types {
                left := MergeTypes(MergeTypes(first, second), third)
                right := MergeTypes(first, MergeTypes(second, third))
                if !reflect.DeepEqual(left, right) {
                    t.Errorf("associativity failed for [%d] %s, [%d] %s, [%d] %s: left=%s right=%s", i, first.String(), j, second.String(), k, third.String(), left.String(), right.String())
                    return
                }
            }
        }
    }
}


func TestMergeTypesAtomicFastPathPreservesLatticePrecedence(t *testing.T) {
	cases := []struct {
		name string
		left, right Type
		want Type
	}{
		{name: "same primitive", left: primitive("number"), right: primitive("number"), want: primitive("number")},
		{name: "different primitives", left: primitive("number"), right: primitive("text"), want: AnyType()},
		{name: "same primitive ignores metadata", left: Type{Kind: TypePrimitive, Name: "number", Open: true}, right: primitive("number"), want: Type{Kind: TypePrimitive, Name: "number", Open: true}},
		{name: "unknown dominates never", left: UnknownType(), right: NeverType(), want: AnyType()},
		{name: "any dominates never", left: AnyType(), right: NeverType(), want: AnyType()},
		{name: "never is identity", left: NeverType(), right: primitive("number"), want: primitive("number")},
		{name: "null widens primitive", left: Type{Kind: TypeNull}, right: primitive("number"), want: NullableType(primitive("number"))},
		{name: "same variable", left: Type{Kind: TypeVariable, Name: "T"}, right: Type{Kind: TypeVariable, Name: "T"}, want: Type{Kind: TypeVariable, Name: "T"}},
		{name: "different variables", left: Type{Kind: TypeVariable, Name: "T"}, right: Type{Kind: TypeVariable, Name: "U"}, want: AnyType()},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := MergeTypes(test.left, test.right)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("MergeTypes() = %#v, want %#v", got, test.want)
			}
		})
	}
}

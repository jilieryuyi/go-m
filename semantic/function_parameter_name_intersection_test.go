package semantic

import "testing"

func TestFunctionParameterIntersectionIgnoresFormalNames(t *testing.T) {
    number := primitive("number")
    textType := primitive("text")
    left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
        {Name: "leftValue", Type: number},
    }, Return: typePointer(number)}
    right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
        {Name: "rightValue", Type: number},
    }, Return: typePointer(number)}

    intersection, ok := narrowerFunctionParameterType(left, right)
    if !ok { t.Fatal("function intersection rejected equivalent signatures with different formal names") }
    if intersection.Kind != TypeFunction || len(intersection.Parameters) != 1 {
        t.Fatalf("intersection = %s, want a one-parameter function", intersection.String())
    }
    if intersection.Parameters[0].Name != "" {
        t.Fatalf("intersection parameter name = %q, want empty because declarations disagree", intersection.Parameters[0].Name)
    }
    if !IsAssignable(intersection, left) || !IsAssignable(intersection, right) {
        t.Fatalf("intersection %s is not assignable to both source function contracts", intersection.String())
    }

    // Names must not affect compatibility, but argument domains still do.
    narrower := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
        {Name: "otherName", Type: textType},
    }, Return: typePointer(number)}
    if _, ok := narrowerFunctionParameterType(left, narrower); !ok {
        t.Fatal("different formal names should not prevent intersection of compatible callable domains")
    }
}

func TestFunctionParameterIntersectionRetainsMatchingFormalName(t *testing.T) {
    number := primitive("number")
    left := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(number)}
    right := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "value", Type: number}}, Return: typePointer(number)}
    got, ok := narrowerFunctionParameterType(left, right)
    if !ok { t.Fatal("identical function contracts should intersect") }
    if got.Parameters[0].Name != "value" {
        t.Fatalf("matching parameter name = %q, want value", got.Parameters[0].Name)
    }
}

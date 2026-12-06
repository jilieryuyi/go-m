package semantic

import "testing"

func TestGreatestLowerBoundComposesMultipleParameterDomains(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")

	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "count", Type: number},
			{Name: "flag", Type: logical},
			{Name: "payload", Type: NullableType(number), Optional: true},
		},
		Return: typePointer(number),
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "amount", Type: text, Optional: true},
			{Name: "flag", Type: logical, Optional: true},
			{Name: "payload", Type: NullableType(text)},
		},
		Return: typePointer(AnyType()),
	}

	got := GreatestLowerBound(left, right)
	if got.Kind != TypeFunction || len(got.Parameters) != 3 {
		t.Fatalf("multi-parameter GLB = %s, want function with 3 parameters", got)
	}
	if got.Parameters[0].Name != "" {
		t.Fatalf("parameter name with conflicting labels = %q, want empty positional name", got.Parameters[0].Name)
	}
	if !got.Parameters[0].Optional || got.Parameters[0].Type.Kind != TypeAny {
		t.Fatalf("first parameter = %#v, want optional any", got.Parameters[0])
	}
	if !got.Parameters[1].Optional || !TypesEqual(got.Parameters[1].Type, logical) {
		t.Fatalf("second parameter = %#v, want optional logical", got.Parameters[1])
	}
	if got.Parameters[2].Optional {
		t.Fatal("third parameter must remain required when both inputs require it")
	}
	if !IsAssignable(got, left) || !IsAssignable(got, right) {
		t.Fatalf("multi-parameter GLB %s is not below both operands", got)
	}
}

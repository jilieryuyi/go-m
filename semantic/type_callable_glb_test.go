package semantic

import "testing"

func TestGreatestLowerBoundComposesCallableVariance(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	any := AnyType()

	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: "value", Type: number,
		}},
		Return: typePointer(number),
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: "value", Type: text, Optional: true,
		}},
		Return: typePointer(any),
	}

	got := GreatestLowerBound(left, right)
	if got.Kind != TypeFunction {
		t.Fatalf("callable GLB = %s, want a composed function type", got)
	}
	if len(got.Parameters) != 1 {
		t.Fatalf("callable GLB has %d parameters, want 1", len(got.Parameters))
	}
	if !got.Parameters[0].Optional {
		t.Fatal("GLB parameter must be optional when either input accepts omission")
	}
	if got.Parameters[0].Type.Kind != TypeAny {
		t.Fatalf("stored GLB parameter type = %s, want any; Optional carries nullability", got.Parameters[0].Type)
	}
	effective := effectiveFunctionParameterType(got.Parameters[0])
	if effective.Kind != TypeNullable || effective.Item == nil || effective.Item.Kind != TypeAny {
		t.Fatalf("effective GLB parameter domain = %s, want exactly nullable<any>", effective)
	}
	if got.Return == nil || !TypesEqual(*got.Return, number) {
		t.Fatalf("GLB return = %v, want number (covariant meet)", got.Return)
	}
	if !IsAssignable(got, left) || !IsAssignable(got, right) {
		t.Fatalf("callable GLB %s must be assignable to both operands", got)
	}
}

func TestGreatestLowerBoundComposesDeepCallableParameters(t *testing.T) {
	const depth = 4096
	number := primitive("number")
	text := primitive("text")

	left, right := number, text
	for i := 0; i < depth; i++ {
		left = Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: left}},
			Return: typePointer(number),
		}
		right = Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: right}},
			Return: typePointer(number),
		}
	}

	got := GreatestLowerBound(left, right)
	for level := 0; level < depth; level++ {
		if got.Kind != TypeFunction || len(got.Parameters) != 1 {
			t.Fatalf("callable GLB chain broke at level %d: %s", level, got)
		}
		got = got.Parameters[0].Type
	}
	if got.Kind != TypeAny {
		t.Fatalf("deep callable parameter GLB leaf = %s, want any", got)
	}
}

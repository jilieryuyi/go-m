package semantic

import "testing"

func TestCallableMeetJoinPreserveLatticeBounds(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	any := AnyType()
	nullableNumber := NullableType(number)

	callbackNumber := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
		Return: typePointer(number),
	}
	callbackText := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: text}},
		Return: typePointer(text),
	}

	values := []Type{
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
			Return: typePointer(number),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: any}},
			Return: typePointer(text),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: nullableNumber, Optional: true}},
			Return: typePointer(any),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: callbackNumber}},
			Return: typePointer(number),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "callback", Type: callbackText}},
			Return: typePointer(text),
		},
	}

	for i, left := range values {
		for j, right := range values {
			meet := GreatestLowerBound(left, right)
			if !IsAssignable(meet, left) || !IsAssignable(meet, right) {
				t.Errorf("callable meet[%d,%d]=%s is not below both operands", i, j, meet)
			}

			join := LeastUpperBound(left, right)
			if !IsAssignable(left, join) || !IsAssignable(right, join) {
				t.Errorf("callable join[%d,%d]=%s is not above both operands", i, j, join)
			}
		}
	}
}

func TestCallableMeetJoinAreOperandOrderIndependent(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	values := []Type{
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "x", Type: number}},
			Return: typePointer(number),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "y", Type: AnyType()}},
			Return: typePointer(text),
		},
		{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "x", Type: NullableType(number), Optional: true}},
			Return: typePointer(AnyType()),
		},
	}

	for i, left := range values {
		for j, right := range values {
			meetLR := GreatestLowerBound(left, right)
			meetRL := GreatestLowerBound(right, left)
			if !IsAssignable(meetLR, meetRL) || !IsAssignable(meetRL, meetLR) {
				t.Errorf("callable meet commutativity[%d,%d]: %s vs %s", i, j, meetLR, meetRL)
			}

			joinLR := LeastUpperBound(left, right)
			joinRL := LeastUpperBound(right, left)
			if !IsAssignable(joinLR, joinRL) || !IsAssignable(joinRL, joinLR) {
				t.Errorf("callable join commutativity[%d,%d]: %s vs %s", i, j, joinLR, joinRL)
			}
		}
	}
}

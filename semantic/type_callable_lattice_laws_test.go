package semantic

import "testing"

func callableFixture(parameter Type, optional bool, result Type, name string) Type {
	return Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{
			Name: name, Type: parameter, Optional: optional,
		}},
		Return: typePointer(result),
	}
}

func equivalentTypes(left, right Type) bool {
	return IsAssignable(left, right) && IsAssignable(right, left)
}

func TestCallableMeetJoinIdempotence(t *testing.T) {
	values := []Type{
		callableFixture(primitive("number"), false, primitive("number"), "x"),
		callableFixture(primitive("number"), true, primitive("text"), "x"),
		callableFixture(NullableType(primitive("number")), false, AnyType(), "y"),
	}
	for index, value := range values {
		meet := GreatestLowerBound(value, value)
		if !equivalentTypes(meet, value) {
			t.Errorf("Meet idempotence[%d]: got %s, want equivalent to %s", index, meet, value)
		}
		join := LeastUpperBound(value, value)
		if !equivalentTypes(join, value) {
			t.Errorf("Join idempotence[%d]: got %s, want equivalent to %s", index, join, value)
		}
	}
}

func TestCallableMeetJoinAssociativityOnSharedDomain(t *testing.T) {
	number := primitive("number")
	values := []Type{
		callableFixture(number, false, primitive("number"), "value"),
		callableFixture(number, false, primitive("text"), "value"),
		callableFixture(number, false, primitive("logical"), "value"),
		callableFixture(number, true, primitive("number"), "value"),
		callableFixture(number, true, primitive("text"), "value"),
	}

	for i, a := range values {
		for j, b := range values {
			for k, c := range values {
				meetLeft := GreatestLowerBound(GreatestLowerBound(a, b), c)
				meetRight := GreatestLowerBound(a, GreatestLowerBound(b, c))
				if !equivalentTypes(meetLeft, meetRight) {
					t.Errorf("Meet associativity[%d,%d,%d]: (%s) vs (%s)", i, j, k, meetLeft, meetRight)
				}

				joinLeft := LeastUpperBound(LeastUpperBound(a, b), c)
				joinRight := LeastUpperBound(a, LeastUpperBound(b, c))
				if !equivalentTypes(joinLeft, joinRight) {
					t.Errorf("Join associativity[%d,%d,%d]: (%s) vs (%s)", i, j, k, joinLeft, joinRight)
				}
			}
		}
	}
}

func TestCallableMeetJoinCommutativityWithNullableOptionalDomains(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	values := []Type{
		callableFixture(number, false, number, "x"),
		callableFixture(number, true, text, "x"),
		callableFixture(NullableType(number), false, AnyType(), "y"),
		callableFixture(AnyType(), true, number, "z"),
	}

	for i, left := range values {
		for j, right := range values {
			meetLR := GreatestLowerBound(left, right)
			meetRL := GreatestLowerBound(right, left)
			if !equivalentTypes(meetLR, meetRL) {
				t.Errorf("Meet commutativity[%d,%d]: %s vs %s", i, j, meetLR, meetRL)
			}

			joinLR := LeastUpperBound(left, right)
			joinRL := LeastUpperBound(right, left)
			if !equivalentTypes(joinLR, joinRL) {
				t.Errorf("Join commutativity[%d,%d]: %s vs %s", i, j, joinLR, joinRL)
			}
		}
	}
}

package semantic

import "testing"

// TestCallableCompositionVarianceMatrix checks the semantic bounds of the
// shared callable composer across parameter domains, return domains and
// optionality. It uses a deterministic Cartesian product so failures are
// reproducible and do not depend on a random seed.
func TestCallableCompositionVarianceMatrix(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	any := AnyType()
	domains := []Type{number, text, any, NullableType(number)}
	optionalities := []bool{false, true}

	var callables []Type
	for _, parameterType := range domains {
		for _, optional := range optionalities {
			for _, returnType := range domains {
				callables = append(callables, Type{
					Kind: TypeFunction,
					Parameters: []FunctionTypeParameter{{
						Name: "value",
						Type: parameterType,
						Optional: optional,
					}},
					Return: typePointer(returnType),
				})
			}
		}
	}

	for i, left := range callables {
		for j, right := range callables {
			meet, ok := combineNestedTypes(left, right, true)
			if !ok {
				t.Errorf("meet(%d,%d) unexpectedly unrepresentable", i, j)
				continue
			}
			if !IsAssignable(meet, left) || !IsAssignable(meet, right) {
				t.Errorf("meet(%d,%d)=%s is not a lower bound", i, j, meet)
			}

			join, ok := combineNestedTypes(left, right, false)
			if !ok {
				t.Errorf("join(%d,%d) unexpectedly unrepresentable", i, j)
				continue
			}
			if !IsAssignable(left, join) || !IsAssignable(right, join) {
				t.Errorf("join(%d,%d)=%s is not an upper bound", i, j, join)
			}
		}
	}
}

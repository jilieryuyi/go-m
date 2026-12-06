package semantic

import "testing"

// TestCombineNestedCallableTypesIsStackSafe exercises the variance switch
// across a deep chain that alternates between parameter and return positions.
// The chain is intentionally built without recursive helpers so the test
// itself does not consume the call stack.
func TestCombineNestedCallableTypesIsStackSafe(t *testing.T) {
	const depth = 12000

	number := primitive("number")
	any := AnyType()
	leftLeaf, rightLeaf := number, any

	left, right := leftLeaf, rightLeaf
	for i := 0; i < depth; i++ {
		if i%2 == 0 {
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
			continue
		}

		left = Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
			Return: typePointer(left),
		}
		right = Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
			Return: typePointer(right),
		}
	}

	for _, operation := range []struct {
		name string
		meet bool
		want TypeKind
	}{
		{name: "meet", meet: true, want: TypePrimitive},
		{name: "join", meet: false, want: TypeAny},
	} {
		t.Run(operation.name, func(t *testing.T) {
			got, ok := combineNestedTypes(left, right, operation.meet)
			if !ok {
				t.Fatal("deep callable composition unexpectedly failed")
			}

			// The chain has 6,000 parameter edges. Each edge reverses the
			// composition operation, so the even number preserves the root
			// operation at the leaf.
			for level := 0; level < depth; level++ {
				if got.Kind != TypeFunction || len(got.Parameters) != 1 {
					t.Fatalf("callable chain broke at level %d: %s", level, got)
				}
				if got.Return == nil {
					t.Fatalf("callable return missing at level %d", level)
				}
				if (depth-1-level)%2 == 0 {
					got = got.Parameters[0].Type
				} else {
					got = *got.Return
				}
			}

			if got.Kind != operation.want {
				t.Fatalf("%s leaf = %s, want kind %v", operation.name, got, operation.want)
			}
		})
	}
}

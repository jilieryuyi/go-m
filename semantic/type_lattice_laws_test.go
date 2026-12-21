package semantic

import "testing"

// TestGreatestLowerBoundLawsForRepresentableTypes checks the algebraic
// contracts that the current type grammar can represent. It deliberately
// excludes recursive graphs and record intersections whose representability
// depends on open/closed row constraints; those have dedicated regressions.
func TestGreatestLowerBoundLawsForRepresentableTypes(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")
	numberList := Type{Kind: TypeList, Item: typePointer(number)}
	nullableNumberList := Type{Kind: TypeList, Item: typePointer(NullableType(number))}
	numberTable := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: number}}})}
	numberFunction := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number}},
		Return: typePointer(number),
	}
	nullableNumberFunction := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "input", Type: NullableType(number)}},
		Return: typePointer(number),
	}

	values := []struct {
		name string
		typ  Type
	}{
		{"number", number},
		{"text", text},
		{"logical", logical},
		{"null", Type{Kind: TypeNull}},
		{"nullable-number", NullableType(number)},
		{"nullable-text", NullableType(text)},
		{"any", AnyType()},
		{"never", NeverType()},
		{"number-list", numberList},
		{"nullable-number-list", nullableNumberList},
		{"number-table", numberTable},
		{"number-function", numberFunction},
		{"nullable-number-function", nullableNumberFunction},
	}

	equivalent := func(left, right Type) bool {
		return IsAssignable(left, right) && IsAssignable(right, left)
	}

	for _, value := range values {
		value := value
		t.Run("idempotent/"+value.name, func(t *testing.T) {
			got := GreatestLowerBound(value.typ, value.typ)
			if !equivalent(got, value.typ) {
				t.Fatalf("GLB(T,T) = %s, want a type equivalent to %s", got, value.typ)
			}
		})
	}

	for i := range values {
		for j := i; j < len(values); j++ {
			left, right := values[i], values[j]
			t.Run("commutative/"+left.name+"/"+right.name, func(t *testing.T) {
				forward := GreatestLowerBound(left.typ, right.typ)
				reverse := GreatestLowerBound(right.typ, left.typ)
				if !equivalent(forward, reverse) {
					t.Fatalf("GLB(%s,%s) = %s; GLB(%s,%s) = %s",
						left.typ, right.typ, forward, right.typ, left.typ, reverse)
				}
			})
		}
	}

	for _, left := range values {
		for _, right := range values {
			left, right := left, right
			t.Run("lower-bound/"+left.name+"/"+right.name, func(t *testing.T) {
				got := GreatestLowerBound(left.typ, right.typ)
				if !IsAssignable(got, left.typ) {
					t.Errorf("GLB(%s,%s) = %s is not assignable to left operand", left.typ, right.typ, got)
				}
				if !IsAssignable(got, right.typ) {
					t.Errorf("GLB(%s,%s) = %s is not assignable to right operand", left.typ, right.typ, got)
				}
			})
		}
	}
}

func TestNamedLatticeOperationsMatchTheirCanonicalImplementations(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	cases := [][2]Type{
		{number, text},
		{number, NullableType(number)},
		{Type{Kind: TypeNull}, NullableType(text)},
		{Type{Kind: TypeList, Item: typePointer(number)}, Type{Kind: TypeList, Item: typePointer(text)}},
	}
	for index, pair := range cases {
		if got, want := LeastUpperBound(pair[0], pair[1]), MergeTypes(pair[0], pair[1]); !TypesEqual(got, want) {
			t.Errorf("case %d: LeastUpperBound = %s, MergeTypes = %s", index, got, want)
		}
		if got, want := GreatestLowerBound(pair[0], pair[1]), GreatestLowerBound(pair[1], pair[0]); !TypesEqual(got, want) {
			t.Errorf("case %d: GLB order changed: %s versus %s", index, got, want)
		}
	}
}

func TestGreatestLowerBoundAssociativityForScalarTypes(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	logical := primitive("logical")
	values := []struct {
		name string
		typ Type
	}{
		{"number", number},
		{"text", text},
		{"logical", logical},
		{"null", Type{Kind: TypeNull}},
		{"nullable-number", NullableType(number)},
		{"nullable-text", NullableType(text)},
		{"nullable-logical", NullableType(logical)},
		{"any", AnyType()},
		{"never", NeverType()},
	}
	equivalent := func(left, right Type) bool {
		return IsAssignable(left, right) && IsAssignable(right, left)
	}
	for _, a := range values {
		for _, b := range values {
			for _, c := range values {
				a, b, c := a, b, c
				t.Run(a.name+"/"+b.name+"/"+c.name, func(t *testing.T) {
					left := GreatestLowerBound(GreatestLowerBound(a.typ, b.typ), c.typ)
					right := GreatestLowerBound(a.typ, GreatestLowerBound(b.typ, c.typ))
					if !equivalent(left, right) {
						t.Fatalf("GLB(GLB(%s,%s),%s) = %s; GLB(%s,GLB(%s,%s)) = %s",
							a.typ, b.typ, c.typ, left, a.typ, b.typ, c.typ, right)
					}
				})
			}
		}
	}
}

func TestGreatestLowerBoundRecordIntersectionIsOrderIndependent(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	left := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "z", Type: number},
		{Name: "shared", Type: number, Optional: true},
	}}
	right := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "shared", Type: number},
		{Name: "a", Type: text},
	}}
	forward := GreatestLowerBound(left, right)
	reverse := GreatestLowerBound(right, left)
	if !TypesEqual(forward, reverse) {
		t.Fatalf("record GLB depends on operand order: forward=%s reverse=%s", forward, reverse)
	}
	if !IsAssignable(forward, left) || !IsAssignable(forward, right) {
		t.Fatalf("record GLB %s is not assignable to both operands", forward)
	}
}

package semantic

import "testing"

func TestGreatestLowerBoundDeepAlternatingTypeGraphIsStackSafe(t *testing.T) {
	const depth = 4096
	build := func(leaf Type) Type {
		current := leaf
		for index := depth - 1; index >= 0; index-- {
			if index%2 == 0 {
				current = Type{Kind: TypeList, Item: typePointer(current)}
			} else {
				current = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: current}}}
			}
		}
		return current
	}

	left := build(primitive("number"))
	right := build(NullableType(primitive("number")))
	got := GreatestLowerBound(left, right)

	for index := 0; index < depth; index++ {
		if index%2 == 0 {
			if got.Kind != TypeList || got.Item == nil {
				t.Fatalf("GLB stopped at list depth %d: %s", index, got.String())
			}
			got = *got.Item
			continue
		}
		if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Name != "value" {
			t.Fatalf("GLB stopped at record depth %d: %s", index, got.String())
		}
		got = got.Fields[0].Type
	}
	if got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("deep GLB leaf = %#v, want primitive number", got)
	}
}

func TestSubstituteTypeHandlesDeepAlternatingTypeGraph(t *testing.T) {
	const depth = 4096
	current := Type{Kind: TypeVariable, Name: "T"}
	for index := depth - 1; index >= 0; index-- {
		if index%2 == 0 {
			current = Type{Kind: TypeList, Item: typePointer(current)}
		} else {
			current = Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: current}}}
		}
	}

	got, err := SubstituteTypeChecked(current, map[string]Type{"T": primitive("number")})
	if err != nil {
		t.Fatalf("deep checked substitution failed: %v", err)
	}
	for index := 0; index < depth; index++ {
		if index%2 == 0 {
			if got.Kind != TypeList || got.Item == nil {
				t.Fatalf("substitution stopped at list depth %d", index)
			}
			got = *got.Item
			continue
		}
		if got.Kind != TypeRecord || len(got.Fields) != 1 || got.Fields[0].Name != "value" {
			t.Fatalf("substitution stopped at record depth %d", index)
		}
		got = got.Fields[0].Type
	}
	if got.Kind != TypePrimitive || got.Name != "number" {
		t.Fatalf("substituted leaf = %#v, want primitive number", got)
	}
}

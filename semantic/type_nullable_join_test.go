package semantic

import "testing"

func TestNullableJoinResultsAreCanonical(t *testing.T) {
	number := primitive("number")
	text := primitive("text")
	left := NullableType(number)
	right := NullableType(text)

	joined, ok := combineNestedTypes(left, right, false)
	if !ok {
		t.Fatal("nullable primitive join should be representable")
	}
	if joined.Kind != TypeAny {
		t.Fatalf("nullable<number> join nullable<text> = %s, want canonical any", joined)
	}
	if !IsAssignable(left, joined) || !IsAssignable(right, joined) {
		t.Fatalf("canonical join %s is not an upper bound", joined)
	}

	reversed, ok := combineNestedTypes(right, left, false)
	if !ok || !TypesEqual(joined, reversed) {
		t.Fatalf("nullable join is not structurally commutative: %s vs %s (ok=%v)", joined, reversed, ok)
	}
}

func TestNullableJoinNormalizationPropagatesThroughContainers(t *testing.T) {
	left := Type{Kind: TypeList, Item: typePointer(NullableType(primitive("number")))}
	right := Type{Kind: TypeList, Item: typePointer(NullableType(primitive("text")))}

	joined, ok := combineNestedTypes(left, right, false)
	if !ok {
		t.Fatal("list join should be representable")
	}
	if joined.Kind != TypeList || joined.Item == nil || joined.Item.Kind != TypeAny {
		t.Fatalf("list nullable join = %s, want list<any>", joined)
	}
	if !IsAssignable(left, joined) || !IsAssignable(right, joined) {
		t.Fatalf("normalized list join %s is not an upper bound", joined)
	}
}

func TestNullableJoinIdempotencePreservesCanonicalShape(t *testing.T) {
	values := []Type{
		NullableType(primitive("number")),
		NullableType(Type{Kind: TypeList, Item: typePointer(primitive("text"))}),
		NullableType(AnyType()),
	}
	for index, value := range values {
		joined, ok := combineNestedTypes(value, value, false)
		if !ok {
			t.Errorf("join[%d] unexpectedly unrepresentable", index)
			continue
		}
		if !TypesEqual(joined, value) {
			t.Errorf("join[%d](x,x) changed canonical shape: %s vs %s", index, joined, value)
		}
	}
}

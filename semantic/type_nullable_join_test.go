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


func TestNullableTypeFlattensDeepChainsIteratively(t *testing.T) {
	const depth = 50000
	value := primitive("text")
	for index := 0; index < depth; index++ {
		child := value
		value = Type{Kind: TypeNullable, Item: &child}
	}

	got := NullableType(value)
	if got.Kind != TypeNullable || got.Item == nil || got.Item.Kind != TypePrimitive || got.Item.Name != "text" {
		t.Fatalf("deep nullable normalization returned unexpected shape: kind=%v item=%#v", got.Kind, got.Item)
	}
}

func TestNullableTypeDeepChainsNormalizeTopAndBottomKinds(t *testing.T) {
	for _, leaf := range []Type{AnyType(), UnknownType(), Type{Kind: TypeNull}, NeverType()} {
		value := leaf
		for index := 0; index < 20000; index++ {
			child := value
			value = Type{Kind: TypeNullable, Item: &child}
		}
		got := NullableType(value)
		switch leaf.Kind {
		case TypeAny, TypeUnknown:
			if got.Kind != leaf.Kind {
				t.Errorf("nullable chain ending in %v normalized to %v", leaf.Kind, got.Kind)
			}
		case TypeNull, TypeNever:
			if got.Kind != TypeNull {
				t.Errorf("nullable chain ending in %v normalized to %v, want null", leaf.Kind, got.Kind)
			}
		}
	}
}

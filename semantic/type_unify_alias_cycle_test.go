package semantic

import "testing"

func TestSubstituteKnownTypeVariablesTerminatesAndPreservesCyclicAliasIdentity(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	variables := map[string]Type{
		"T": {Kind: TypeList, Item: typePointer(uVariable)},
		"U": {Kind: TypeTable, Row: typePointer(tVariable)},
	}

	got := substituteKnownTypeVariables(tVariable, variables)
	if want := "list<table<T>>"; got.String() != want {
		t.Fatalf("substitution = %s, want %s", got.String(), want)
	}

	// Resolving from the other entry point must preserve that entry point's
	// unresolved identity rather than inventing a concrete type.
	got = substituteKnownTypeVariables(uVariable, variables)
	if want := "table<list<U>>"; got.String() != want {
		t.Fatalf("reverse substitution = %s, want %s", got.String(), want)
	}
}

func TestSubstituteKnownTypeVariablesResolvesKnownAliasesBesideCycles(t *testing.T) {
	tVariable := Type{Kind: TypeVariable, Name: "T"}
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	vVariable := Type{Kind: TypeVariable, Name: "V"}
	variables := map[string]Type{
		"T": {Kind: TypeRecord, Fields: []TypeField{
			{Name: "Cycle", Type: Type{Kind: TypeList, Item: typePointer(uVariable)}},
			{Name: "Known", Type: vVariable},
		}},
		"U": {Kind: TypeTable, Row: typePointer(tVariable)},
		"V": primitive("number"),
	}

	got := substituteKnownTypeVariables(tVariable, variables)
	if want := "record{Cycle: list<table<T>>, Known: number}"; got.String() != want {
		t.Fatalf("substitution = %s, want %s", got.String(), want)
	}
}

func TestSubstituteKnownTypeVariablesReturnsDetachedCompositeTypes(t *testing.T) {
	uVariable := Type{Kind: TypeVariable, Name: "U"}
	source := Type{Kind: TypeList, Item: typePointer(uVariable)}
	variables := map[string]Type{"U": Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
	}}}

	got := substituteKnownTypeVariables(source, variables)
	got.Item.Fields[0].Type.Name = "mutated"

	if got.Item.Fields[0].Type.Name != "mutated" {
		t.Fatal("test mutation was not applied to the returned type")
	}
	if variables["U"].Fields[0].Type.Name != "number" {
		t.Fatalf("substitution mutated caller binding: %#v", variables["U"])
	}
	if source.Item.Name != "U" {
		t.Fatalf("substitution mutated source type: %#v", source)
	}
}

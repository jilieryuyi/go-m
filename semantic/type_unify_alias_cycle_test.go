package semantic

import (
	"fmt"
	"reflect"
	"testing"
)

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
func TestSolveGenericSubstitutionConstraintsPropagatesEvidenceAcrossAliasSCC(t *testing.T) {
    candidate := map[string]Type{
        "A": {Kind: TypeVariable, Name: "B"},
        "B": {Kind: TypeVariable, Name: "A"},
    }
    constraints := NewGenericConstraintSet()
    if err := constraints.AddLowerBoundAt("B", primitive("number"), "call.argument"); err != nil { t.Fatal(err) }
    if err := solveGenericSubstitutionConstraints(candidate, constraints); err != nil { t.Fatal(err) }
    for _, name := range []string{"A", "B"} {
        if got := candidate[name].String(); got != "number" { t.Fatalf("%s = %s, want number", name, got) }
    }
}

func TestSolveGenericSubstitutionConstraintsKeepsAliasSCCAtomicOnConflict(t *testing.T) {
    candidate := map[string]Type{
        "A": {Kind: TypeVariable, Name: "B"},
        "B": {Kind: TypeVariable, Name: "A"},
    }
    before := cloneGenericSubstitution(candidate)
    constraints := NewGenericConstraintSet()
    if err := constraints.AddLowerBound("A", primitive("number")); err != nil { t.Fatal(err) }
    if err := constraints.AddLowerBound("B", primitive("text")); err != nil { t.Fatal(err) }
    if err := solveGenericSubstitutionConstraints(candidate, constraints); err == nil {
        t.Fatal("expected conflicting evidence in alias SCC")
    }
    if !reflect.DeepEqual(candidate, before) { t.Fatalf("failed solve partially published aliases: %#v", candidate) }
}


func TestSubstituteTypeVariablesHandlesDeepTypes(t *testing.T) {
	const depth = 20000
	source := Type{Kind: TypeVariable, Name: "T"}
	for i := 0; i < depth; i++ {
		child := source
		source = Type{Kind: TypeList, Item: &child}
	}
	got := substituteTypeVariables(source, map[string]Type{"T": primitive("number")})
	for i := 0; i < depth; i++ {
		if got.Kind != TypeList || got.Item == nil { t.Fatalf("substitution stopped at depth %d", i) }
		got = *got.Item
	}
	if got.Kind != TypePrimitive || got.Name != "number" { t.Fatalf("substitution leaf = %#v, want number", got) }
}

func TestSubstituteTypeVariablesKeepsAliasCyclesUnknown(t *testing.T) {
	variables := map[string]Type{
		"A": {Kind: TypeVariable, Name: "B"},
		"B": {Kind: TypeRecord, Fields: []TypeField{
			{Name: "cycle", Type: Type{Kind: TypeVariable, Name: "A"}},
			{Name: "known", Type: primitive("number")},
		}},
	}
	got := substituteTypeVariables(Type{Kind: TypeVariable, Name: "A"}, variables)
	if got.Kind != TypeRecord || len(got.Fields) != 2 { t.Fatalf("substitution = %#v, want record", got) }
	if got.Fields[0].Type.Kind != TypeUnknown { t.Fatalf("cyclic alias = %#v, want unknown", got.Fields[0].Type) }
	if got.Fields[1].Type.Name != "number" { t.Fatalf("known sibling = %#v, want number", got.Fields[1].Type) }
}


func TestSubstituteKnownTypeVariablesHandlesDeepAliasChains(t *testing.T) {
	const depth = 20000
	variables := make(map[string]Type, depth)
	for i := 0; i < depth-1; i++ {
		variables[fmt.Sprintf("T%d", i)] = Type{Kind: TypeVariable, Name: fmt.Sprintf("T%d", i+1)}
	}
	variables[fmt.Sprintf("T%d", depth-1)] = primitive("number")
	got := substituteKnownTypeVariables(Type{Kind: TypeVariable, Name: "T0"}, variables)
	if got.Kind != TypePrimitive || got.Name != "number" { t.Fatalf("deep alias result = %#v, want number", got) }
}

func TestSubstituteTypeVariablesHandlesDeepAliasChains(t *testing.T) {
	const depth = 20000
	variables := make(map[string]Type, depth)
	for i := 0; i < depth-1; i++ {
		variables[fmt.Sprintf("T%d", i)] = Type{Kind: TypeVariable, Name: fmt.Sprintf("T%d", i+1)}
	}
	variables[fmt.Sprintf("T%d", depth-1)] = primitive("logical")
	got := substituteTypeVariables(Type{Kind: TypeVariable, Name: "T0"}, variables)
	if got.Kind != TypePrimitive || got.Name != "logical" { t.Fatalf("deep full alias result = %#v, want logical", got) }
}

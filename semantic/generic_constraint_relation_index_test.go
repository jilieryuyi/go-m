package semantic

import (
	"fmt"
	"testing"
)

func assertGenericRelationIndexConsistent(t *testing.T, constraints *GenericConstraintSet) {
	t.Helper()
	if constraints.relationIndex == nil {
		t.Fatal("relation index is nil")
	}
	if len(constraints.relationIndex) != len(constraints.relations) {
		t.Fatalf("relation index size = %d, relation count = %d", len(constraints.relationIndex), len(constraints.relations))
	}
	for index, relation := range constraints.relations {
		key := genericConstraintRelationKey{sub: relation.Sub, super: relation.Super}
		if got, ok := constraints.relationIndex[key]; !ok || got != index {
			t.Fatalf("index[%q <: %q] = %d, %v; want %d", relation.Sub, relation.Super, got, ok, index)
		}
	}
}

func TestGenericConstraintRelationIndexTracksMutationAndClone(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for index := 0; index < 128; index++ {
		sub := fmt.Sprintf("T%03d", index)
		super := fmt.Sprintf("T%03d", index+1)
		if err := constraints.AddSubtypeRelation(sub, super); err != nil { t.Fatal(err) }
	}
	assertGenericRelationIndexConsistent(t, constraints)

	location := SourceSpan{File: "index.m", Start: 1, End: 2}
	if err := constraints.AddSubtypeRelationAt("T050", "T051", &location); err != nil { t.Fatal(err) }
	assertGenericRelationIndexConsistent(t, constraints)
	if len(constraints.relations) != 128 {
		t.Fatalf("duplicate logical relation count = %d, want 128", len(constraints.relations))
	}

	if !constraints.RemoveSubtypeRelation("T040", "T041") { t.Fatal("expected relation removal") }
	assertGenericRelationIndexConsistent(t, constraints)

	clone := constraints.Clone()
	assertGenericRelationIndexConsistent(t, clone)
	if err := clone.AddSubtypeRelation("T999", "T1000"); err != nil { t.Fatal(err) }
	assertGenericRelationIndexConsistent(t, clone)
	assertGenericRelationIndexConsistent(t, constraints)
	if _, exists := constraints.relationIndex[genericConstraintRelationKey{sub: "T999", super: "T1000"}]; exists {
		t.Fatal("clone mutation leaked into original relation index")
	}
}

func TestGenericConstraintRelationIndexBuildsForZeroValueSet(t *testing.T) {
	var constraints GenericConstraintSet
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B", "C"); err != nil { t.Fatal(err) }
	assertGenericRelationIndexConsistent(t, &constraints)
}

package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintSubtypeCyclePropagatesLowerEvidence(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B", "A"); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "call.argument"); err != nil { t.Fatal(err) }

	solved, err := constraints.Solve()
	if err != nil { t.Fatalf("Solve() error = %v", err) }
	for _, name := range []string{"A", "B"} {
		if got, ok := solved[name]; !ok || got.Kind != TypePrimitive || got.Name != "number" {
			t.Fatalf("Solve()[%s] = %v, present=%v; want number", name, got, ok)
		}
	}
}

func TestGenericConstraintSubtypeCyclePropagatesUpperEvidence(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B", "A"); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBoundAt("A", primitive("number"), "declared.upper"); err != nil { t.Fatal(err) }
	if err := constraints.AddLowerBoundAt("B", primitive("number"), "actual.argument"); err != nil { t.Fatal(err) }

	solved, err := constraints.Solve()
	if err != nil { t.Fatalf("Solve() error = %v", err) }
	for _, name := range []string{"A", "B"} {
		if got, ok := solved[name]; !ok || got.Kind != TypePrimitive || got.Name != "number" {
			t.Fatalf("Solve()[%s] = %v, present=%v; want number", name, got, ok)
		}
	}
}

func TestGenericConstraintSubtypeCycleReportsStableConflict(t *testing.T) {
	build := func(reverse bool) *GenericConstraintSet {
		constraints := NewGenericConstraintSet()
		relations := []GenericTypeRelation{{Sub:"A",Super:"B"},{Sub:"B",Super:"A"}}
		if reverse { relations[0],relations[1] = relations[1],relations[0] }
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation.Sub,relation.Super); err != nil { t.Fatal(err) }
		}
		if reverse {
			if err := constraints.AddLowerBoundAt("B",primitive("text"),"source.text"); err != nil { t.Fatal(err) }
			if err := constraints.AddLowerBoundAt("A",primitive("number"),"source.number"); err != nil { t.Fatal(err) }
		} else {
			if err := constraints.AddLowerBoundAt("A",primitive("number"),"source.number"); err != nil { t.Fatal(err) }
			if err := constraints.AddLowerBoundAt("B",primitive("text"),"source.text"); err != nil { t.Fatal(err) }
		}
		return constraints
	}

	_, firstErr := build(false).Solve()
	_, reverseErr := build(true).Solve()
	var first, reversed *GenericConstraintError
	if !errors.As(firstErr,&first) || !errors.As(reverseErr,&reversed) {
		t.Fatalf("expected GenericConstraintError, got %v and %v",firstErr,reverseErr)
	}
	if first.Variable != reversed.Variable || first.Constraint != reversed.Constraint ||
		first.First.String() != reversed.First.String() || first.Second.String() != reversed.Second.String() {
		t.Fatalf("cycle conflict depends on insertion order: %#v vs %#v",first,reversed)
	}
}

func TestGenericConstraintCycleWithoutEvidenceRemainsUnresolved(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A","B"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelation("B","A"); err != nil { t.Fatal(err) }
	solved, err := constraints.Solve()
	if err != nil { t.Fatalf("Solve() error = %v",err) }
	if len(solved) != 0 { t.Fatalf("Solve() = %v, want no inferred bindings",solved) }
}

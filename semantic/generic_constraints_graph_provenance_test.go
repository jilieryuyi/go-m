package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintSetMergesProvenanceAcrossDiamondRelations(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("B", primitive("number"), "argument.left"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("C", primitive("number"), "argument.right"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("B", "A"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("C", "A"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("A", primitive("text"), "declared.result"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPath, "argument.left; argument.right"; got != want {
		t.Fatalf("lower provenance = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPath, "declared.result"; got != want {
		t.Fatalf("upper provenance = %q, want %q", got, want)
	}
}

func TestGenericConstraintSetProvenancePropagationConvergesAcrossCycles(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "source.value"); err != nil {
		t.Fatal(err)
	}
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}, {"C", "A"}, {"A", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddUpperBoundAt("C", primitive("text"), "target.bound"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPath, "source.value"; got != want {
		t.Fatalf("cyclic provenance = %q, want %q", got, want)
	}
}

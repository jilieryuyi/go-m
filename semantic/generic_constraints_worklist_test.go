package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintWorklistPropagatesAcrossReverseOrderedChain(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("Z", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	// Deliberately declare the chain from the destination backwards. A single
	// ordered pass cannot carry the bound through all edges.
	for _, relation := range [][2]string{{"X", "W"}, {"Y", "X"}, {"Z", "Y"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddUpperBoundAt("W", primitive("text"), "declared.result"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.Variable, "W"; got != want {
		t.Fatalf("conflicting variable = %q, want %q", got, want)
	}
	if got, want := constraintErr.FirstPath, "argument.value"; got != want {
		t.Fatalf("lower provenance = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPath, "declared.result"; got != want {
		t.Fatalf("upper provenance = %q, want %q", got, want)
	}
}

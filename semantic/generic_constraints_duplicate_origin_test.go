package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintSetPreservesRepeatedBoundOriginsAtCollection(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, path := range []string{"argument.first", "argument.second", "argument.first"} {
		if err := constraints.AddLowerBoundAt("T", primitive("number"), path); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddUpperBoundAt("T", primitive("text"), "declared.bound"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPath, "argument.first; argument.second"; got != want {
		t.Fatalf("lower provenance = %q, want %q", got, want)
	}
}

func TestGenericConstraintSetPreservesRepeatedUpperBoundOriginsAtCollection(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"declared.first", "declared.second", "declared.first"} {
		if err := constraints.AddUpperBoundAt("T", primitive("text"), path); err != nil {
			t.Fatal(err)
		}
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.SecondPath, "declared.first; declared.second"; got != want {
		t.Fatalf("upper provenance = %q, want %q", got, want)
	}
}

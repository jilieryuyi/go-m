package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintSetPreservesOriginsAfterLowerBoundMerge(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.values.item"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("A", NullableType(primitive("number")), "argument.optional.item"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("B", primitive("number"), "declared.result"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPath, "argument.optional.item; argument.values.item"; got != want {
		t.Fatalf("merged lower-bound origin = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPath, "declared.result"; got != want {
		t.Fatalf("upper-bound origin = %q, want %q", got, want)
	}
}

func TestGenericConstraintSetKeepsKnownOriginWhenOtherEvidenceIsUnspecified(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBound("T", NullableType(primitive("number"))); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("T", primitive("number"), "declared.bound"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPath, "argument.value"; got != want {
		t.Fatalf("lower-bound origin = %q, want %q", got, want)
	}
}

package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintSetReportsPropagationRouteAcrossRelationChain(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("A", NullableType(primitive("number")), "argument.optional"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("C", primitive("number"), "declared.result"); err != nil {
		t.Fatal(err)
	}
	for _, relation := range [][2]string{{"A", "B"}, {"B", "C"}} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPropagation, "A -> B -> C"; got != want {
		t.Fatalf("lower propagation = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPropagation, "C"; got != want {
		t.Fatalf("upper propagation = %q, want %q", got, want)
	}
}

func TestGenericConstraintSetChoosesShortestDeterministicPropagationRoute(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	for _, relation := range [][2]string{
		{"A", "B"}, {"B", "D"}, {"A", "C"}, {"C", "D"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	// Add a conflicting bound at D so Solve exposes the route selected for
	// the propagated evidence.
	if err := constraints.AddLowerBoundAt("D", NullableType(primitive("number")), "other.argument"); err != nil {
		t.Fatal(err)
	}
	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.FirstPropagation, "A -> B -> D"; got != want {
		t.Fatalf("propagation = %q, want deterministic shortest route %q", got, want)
	}
}

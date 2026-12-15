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
	if err := constraints.AddUpperBoundAt("C", primitive("text"), "declared.result"); err != nil {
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
	if got, want := constraintErr.Variable, "A"; got != want {
		t.Fatalf("conflict variable = %q, want %q", got, want)
	}
	if got, want := constraintErr.FirstPropagation, "A"; got != want {
		t.Fatalf("lower propagation = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPropagation, "C -> B -> A"; got != want {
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
	// An incompatible upper bound at D makes Solve expose the route
	// selected for the propagated lower evidence.
	if err := constraints.AddUpperBoundAt("D", primitive("text"), "declared.result"); err != nil {
		t.Fatal(err)
	}
	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("error = %v, want *GenericConstraintError", err)
	}
	if got, want := constraintErr.Variable, "A"; got != want {
		t.Fatalf("conflict variable = %q, want %q", got, want)
	}
	if got, want := constraintErr.FirstPropagation, "A"; got != want {
		t.Fatalf("lower propagation = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPropagation, "D -> B -> A"; got != want {
		t.Fatalf("upper propagation = %q, want deterministic shortest route %q", got, want)
	}
}

func TestGenericConstraintSetPropagatesBothPolaritiesAcrossRelationChainDeterministically(t *testing.T) {
	build := func(relations [][2]string) *GenericConstraintSet {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddUpperBoundAt("C", primitive("text"), "declared.result"); err != nil {
			t.Fatal(err)
		}
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		return constraints
	}
	orders := map[string][2][2]string{
		"forward insertion": {{"A", "B"}, {"B", "C"}},
		"reverse insertion": {{"B", "C"}, {"A", "B"}},
	}
	var baseline string
	for name, order := range orders {
		constraints := build([][2]string{order[0], order[1]})
		_, err := constraints.Solve()
		var constraintErr *GenericConstraintError
		if !errors.As(err, &constraintErr) {
			t.Fatalf("%s: Solve() error = %v, want *GenericConstraintError", name, err)
		}
		if got, want := constraintErr.FirstPropagation, "A"; got != want {
			t.Errorf("%s: lower propagation = %q, want %q", name, got, want)
		}
		if got, want := constraintErr.SecondPropagation, "C -> B -> A"; got != want {
			t.Errorf("%s: upper propagation = %q, want %q", name, got, want)
		}
		if got, want := constraintErr.FirstPath, "argument.value"; got != want {
			t.Errorf("%s: lower source = %q, want %q", name, got, want)
		}
		if got, want := constraintErr.SecondPath, "declared.result"; got != want {
			t.Errorf("%s: upper source = %q, want %q", name, got, want)
		}
		if baseline == "" {
			baseline = constraintErr.Error()
		} else if got := constraintErr.Error(); got != baseline {
			t.Errorf("%s: relation insertion order changed diagnostic: %q != %q", name, got, baseline)
		}
	}
}

func TestGenericConstraintSetTerminatesOnCyclicRelationsAndKeepsShortestRoutes(t *testing.T) {
	build := func(relations [][2]string) *GenericConstraintSet {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.seed"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddUpperBoundAt("C", primitive("text"), "declared.limit"); err != nil {
			t.Fatal(err)
		}
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		return constraints
	}
	cycle := [][2]string{{"A", "B"}, {"B", "C"}, {"C", "A"}, {"A", "C"}}
	reversed := [][2]string{{"A", "C"}, {"C", "A"}, {"B", "C"}, {"A", "B"}}
	for name, relations := range map[string][][2]string{"cycle": cycle, "reverse insertion": reversed} {
		_, err := build(relations).Solve()
		var constraintErr *GenericConstraintError
		if !errors.As(err, &constraintErr) {
			t.Fatalf("%s: Solve() error = %v, want *GenericConstraintError", name, err)
		}
		if got, want := constraintErr.Variable, "A"; got != want {
			t.Errorf("%s: conflict variable = %q, want %q", name, got, want)
		}
		if got, want := constraintErr.FirstPropagation, "A"; got != want {
			t.Errorf("%s: lower route = %q, want shortest route %q", name, got, want)
		}
		if got, want := constraintErr.SecondPropagation, "C -> A"; got != want {
			t.Errorf("%s: upper route = %q, want shortest route %q", name, got, want)
		}
		if got, want := constraintErr.FirstPath, "argument.seed"; got != want {
			t.Errorf("%s: lower source = %q, want %q", name, got, want)
		}
		if got, want := constraintErr.SecondPath, "declared.limit"; got != want {
			t.Errorf("%s: upper source = %q, want %q", name, got, want)
		}
	}
}

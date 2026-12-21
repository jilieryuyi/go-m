package semantic

import (
	"errors"
	"reflect"
	"testing"
)

func TestGenericConstraintWorklistPropagatesLowerBoundsThroughCycles(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"},
		{"B", "C"},
		{"C", "A"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "seed.argument"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for _, name := range []string{"A", "B", "C"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("%s = %v, want number", name, typ)
		}
	}
}

func TestGenericConstraintWorklistPropagatesUpperBoundsAgainstRelationDirection(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"},
		{"B", "C"},
		{"C", "A"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddUpperBoundAt("C", primitive("number"), "declared.output"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.input"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for _, name := range []string{"A", "B", "C"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("%s = %v, want number", name, typ)
		}
	}
}

func TestGenericConstraintWorklistCycleDoesNotGrowPropagationRoutes(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"},
		{"B", "C"},
		{"C", "A"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "source.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("C", primitive("text"), "target.annotation"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("Solve() error = %v, want *GenericConstraintError", err)
	}
	if constraintErr.Variable != "A" {
		t.Fatalf("conflicting variable = %q, want A", constraintErr.Variable)
	}
	if constraintErr.FirstPath != "source.value" || constraintErr.SecondPath != "target.annotation" {
		t.Fatalf("provenance = (%q, %q), want original source paths", constraintErr.FirstPath, constraintErr.SecondPath)
	}
	if constraintErr.FirstPropagation == "" || constraintErr.SecondPropagation == "" {
		t.Fatalf("cycle conflict lost propagation routes: %#v", constraintErr)
	}
	if got, want := constraintErr.FirstPropagation, "A"; got != want {
		t.Fatalf("shortest lower route = %q, want %q", got, want)
	}
	if got, want := constraintErr.SecondPropagation, "C -> B -> A"; got != want {
		t.Fatalf("shortest upper route = %q, want %q", got, want)
	}
}

func TestGenericConstraintSolveCycleIsIndependentOfRelationInsertionOrder(t *testing.T) {
	build := func(relations [][2]string) (map[string]Type, error) {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("A", primitive("number"), "source"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddUpperBoundAt("C", primitive("number"), "target"); err != nil {
			t.Fatal(err)
		}
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		return constraints.Solve()
	}

	forward := [][2]string{{"A", "B"}, {"B", "C"}, {"C", "A"}}
	reverse := [][2]string{{"C", "A"}, {"B", "C"}, {"A", "B"}}
	first, firstErr := build(forward)
	second, secondErr := build(reverse)
	if (firstErr == nil) != (secondErr == nil) {
		t.Fatalf("cycle solve error differs by insertion order: %v vs %v", firstErr, secondErr)
	}
	if firstErr != nil {
		var left, right *GenericConstraintError
		if !errors.As(firstErr, &left) || !errors.As(secondErr, &right) {
			t.Fatalf("unexpected errors: %v / %v", firstErr, secondErr)
		}
		if left.Error() != right.Error() {
			t.Fatalf("cycle diagnostics depend on relation insertion order: %q != %q", left.Error(), right.Error())
		}
		return
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("cycle substitutions depend on relation insertion order: %#v != %#v", first, second)
	}
}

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


func TestGenericConstraintWorklistMergesNestedEvidenceBeforeUpperBoundCheck(t *testing.T) {
	number := primitive("number")
	unknown := UnknownType()
	listOf := func(item Type) Type {
		return Type{Kind: TypeList, Item: typePointer(item)}
	}

	build := func(reverse bool) *GenericConstraintSet {
		constraints := NewGenericConstraintSet()
		if err := constraints.AddLowerBoundAt("A", listOf(unknown), "argument.unknown"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddLowerBoundAt("B", listOf(number), "argument.number"); err != nil {
			t.Fatal(err)
		}
		if err := constraints.AddUpperBoundAt("T", listOf(number), "declared.result"); err != nil {
			t.Fatal(err)
		}
		relations := [][2]string{{"A", "T"}, {"B", "T"}}
		if reverse {
			relations[0], relations[1] = relations[1], relations[0]
		}
		for _, relation := range relations {
			if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
				t.Fatal(err)
			}
		}
		return constraints
	}

	for _, reverse := range []bool{false, true} {
		name := "forward"
		if reverse {
			name = "reverse"
		}
		t.Run(name, func(t *testing.T) {
			solved, err := build(reverse).Solve()
			if err != nil {
				t.Fatalf("Solve() error = %v", err)
			}
			got, ok := solved["T"]
			if !ok {
				t.Fatal("solver omitted T despite concrete lower evidence")
			}
			if want := "list<number>"; got.String() != want {
				t.Fatalf("T = %s, want %s", got, want)
			}
			if !IsAssignable(got, listOf(number)) {
				t.Fatalf("T = %s does not satisfy upper bound list<number>", got)
			}
		})
	}
}

func TestGenericConstraintWorklistPreservesNestedConflictProvenance(t *testing.T) {
	listOf := func(item Type) Type {
		return Type{Kind: TypeList, Item: typePointer(item)}
	}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", listOf(primitive("number")), "argument.numeric.items"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("B", listOf(primitive("text")), "argument.text.items"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("A", "T"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("B", "T"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) {
		t.Fatalf("Solve() error = %v, want *GenericConstraintError", err)
	}
	if constraintErr.Variable != "T" {
		t.Fatalf("conflicting variable = %q, want T", constraintErr.Variable)
	}
	if constraintErr.FirstPath == "" || constraintErr.SecondPath == "" {
		t.Fatalf("nested conflict lost source provenance: first=%q second=%q", constraintErr.FirstPath, constraintErr.SecondPath)
	}
	if constraintErr.MismatchPath != "item" {
		t.Fatalf("mismatch path = %q, want item", constraintErr.MismatchPath)
	}
}

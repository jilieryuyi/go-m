package semantic

import "testing"

func TestGenericConstraintSolveFlatArcRangesHandleIsolatedAndLowerOnlyComponents(t *testing.T) {
	constraints := NewGenericConstraintSet()
	for _, relation := range [][2]string{
		{"A", "B"}, {"B", "C"},
		{"D", "E"}, {"E", "D"},
		{"F", "G"},
	} {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"A", "D", "F", "orphan"} {
		if err := constraints.AddLowerBoundAt(name, primitive("number"), "lower."+name); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddUpperBoundAt("orphan", AnyType(), "upper.orphan"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "orphan"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("substitution[%q] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

func TestGenericConstraintSolveNoRelationsWithIndependentEvidence(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("Solo", primitive("number"), "solo.lower"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("Solo", AnyType(), "solo.upper"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if typ, ok := got["Solo"]; !ok || typ.String() != "number" {
		t.Fatalf("substitution[Solo] = %v, present=%v; want number", typ, ok)
	}
}

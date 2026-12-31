package semantic

import "testing"

func TestGenericConstraintSolveFlatComponentArcRangesPreservePolarity(t *testing.T) {
	constraints := NewGenericConstraintSet()
	relations := [][2]string{
		{"A", "B"}, {"B", "A"},
		{"B", "C"},
		{"C", "D"}, {"D", "C"},
		{"D", "E"}, {"E", "F"},
		{"F", "G"}, {"G", "F"},
		{"G", "H"},
		{"H", "I"}, {"I", "H"},
	}
	for _, relation := range relations {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "flat.lower"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("I", AnyType(), "flat.upper"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if len(got) != 9 {
		t.Fatalf("substitution count = %d, want 9", len(got))
	}
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("substitution[%q] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

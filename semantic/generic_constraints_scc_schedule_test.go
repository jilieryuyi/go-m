package semantic

import "testing"

func TestGenericConstraintSolvePropagatesAcrossOrderedSCCs(t *testing.T) {
	constraints := NewGenericConstraintSet()
	relations := [][2]string{
		{"A", "B"}, {"B", "A"},
		{"B", "C"},
		{"C", "D"}, {"D", "C"},
		{"D", "E"},
		{"E", "F"}, {"F", "E"},
	}
	for _, relation := range relations {
		if err := constraints.AddSubtypeRelation(relation[0], relation[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("F", primitive("number"), "result.value"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	for _, name := range []string{"A", "B", "C", "D", "E", "F"} {
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("substitution[%s] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

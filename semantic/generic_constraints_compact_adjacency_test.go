package semantic

import (
	"fmt"
	"testing"
)

func TestGenericConstraintSolveCompactInternalAdjacencyInDenseSCC(t *testing.T) {
	const count = 96
	constraints := NewGenericConstraintSet()
	for index := 0; index < count; index++ {
		from := fmt.Sprintf("N%03d", index)
		for _, offset := range []int{1, 2, 7, 19} {
			to := fmt.Sprintf("N%03d", (index+offset)%count)
			if err := constraints.AddSubtypeRelation(from, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := constraints.AddLowerBoundAt("N000", primitive("number"), "dense.lower"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("N048", AnyType(), "dense.upper"); err != nil {
		t.Fatal(err)
	}

	got, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v", err)
	}
	if len(got) != count {
		t.Fatalf("substitution count = %d, want %d", len(got), count)
	}
	for index := 0; index < count; index++ {
		name := fmt.Sprintf("N%03d", index)
		if typ, ok := got[name]; !ok || typ.String() != "number" {
			t.Fatalf("substitution[%q] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

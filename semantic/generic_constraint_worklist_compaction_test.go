package semantic

import "testing"

func TestGenericConstraintSolveCompactsLongReverseWorklist(t *testing.T) {
	const count = 2048
	constraints := NewGenericConstraintSet()
	for index := 0; index < count-1; index++ {
		if err := constraints.AddSubtypeRelation(genericTestVariableName(index), genericTestVariableName(index+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := constraints.AddLowerBound(genericTestVariableName(0), primitive("number")); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBound(genericTestVariableName(count-1), AnyType()); err != nil {
		t.Fatal(err)
	}
	got, err := constraints.Solve()
	if err != nil { t.Fatalf("Solve() error = %v", err) }
	if len(got) != count { t.Fatalf("substitution count = %d, want %d", len(got), count) }
	want := primitive("number").String()
	for index := 0; index < count; index++ {
		name := genericTestVariableName(index)
		if typ, ok := got[name]; !ok || typ.String() != want {
			t.Fatalf("substitution[%q] = %v, present=%v; want number", name, typ, ok)
		}
	}
}

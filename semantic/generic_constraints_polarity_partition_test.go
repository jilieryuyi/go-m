package semantic

import "testing"

func TestGenericConstraintSolvePolarityIndexedSCCArcsPreserveBothDirections(t *testing.T) {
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
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "lower.seed"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("F", primitive("string"), "upper.seed"); err != nil {
		t.Fatal(err)
	}

	_, err := constraints.Solve()
	if err == nil {
		t.Fatal("Solve() error = nil, want lower/upper conflict propagated across SCCs")
	}
	constraintError, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Solve() error type = %T, want *GenericConstraintError", err)
	}
	if constraintError.Variable != "A" {
		t.Fatalf("conflict variable = %q, want A", constraintError.Variable)
	}
	if constraintError.FirstPath != "lower.seed" || constraintError.SecondPath != "upper.seed" {
		t.Fatalf("conflict provenance = (%q, %q), want (lower.seed, upper.seed)",
			constraintError.FirstPath, constraintError.SecondPath)
	}
	if constraintError.FirstPropagation == "" || constraintError.SecondPropagation == "" {
		t.Fatalf("propagation routes = (%q, %q), want both routes preserved",
			constraintError.FirstPropagation, constraintError.SecondPropagation)
	}
}

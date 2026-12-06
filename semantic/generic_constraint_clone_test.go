package semantic

import "testing"

func TestGenericConstraintSetCloneIsIndependent(t *testing.T) {
	original := NewGenericConstraintSet()
	if err := original.AddLowerBoundAt("T", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := original.AddUpperBoundAt("T", AnyType(), "return.value"); err != nil {
		t.Fatal(err)
	}
	if err := original.AddSubtypeRelation("T", "U"); err != nil {
		t.Fatal(err)
	}

	branch := original.Clone()
	if err := branch.AddLowerBoundAt("U", primitive("number"), "callback.result"); err != nil {
		t.Fatal(err)
	}
	if err := branch.AddLowerBoundAt("T", primitive("text"), "branch.only"); err != nil {
		t.Fatal(err)
	}

	// Mutating the source after cloning must not leak into the branch either.
	if err := original.AddLowerBoundAt("V", primitive("logical"), "original.only"); err != nil {
		t.Fatal(err)
	}
	if _, ok := branch.variables["U"]; !ok {
		t.Fatal("cloned relation endpoint U was not retained")
	}
	if got := branch.lowerSources["T"][primitive("number").String()]; got != "argument.value" {
		t.Fatalf("cloned provenance = %q, want argument.value", got)
	}
	if _, ok := branch.lowerSources["V"][primitive("logical").String()]; ok {
		t.Fatal("source mutation leaked into clone provenance")
	}
	if _, ok := original.lowerSources["T"][primitive("text").String()]; ok {
		t.Fatal("clone mutation leaked into source provenance")
	}

	originalResult, err := original.Solve()
	if err != nil { t.Fatalf("original Solve() error = %v", err) }
	if _, ok := originalResult["T"]; !ok {
		t.Fatal("original T substitution missing")
	}
	branchResult, err := branch.Solve()
	if err == nil {
		t.Fatal("branch Solve() error = nil, want conflicting lower-bound error")
	}
	if branchResult != nil {
		t.Fatalf("failed branch Solve() result = %#v, want nil", branchResult)
	}
}

func TestGenericConstraintSetCloneOfNilIsEmpty(t *testing.T) {
	var original *GenericConstraintSet
	clone := original.Clone()
	if clone == nil {
		t.Fatal("Clone() = nil, want empty set")
	}
	if got, err := clone.Solve(); err != nil || len(got) != 0 {
		t.Fatalf("empty clone Solve() = %#v, %v; want empty result and nil error", got, err)
	}
}

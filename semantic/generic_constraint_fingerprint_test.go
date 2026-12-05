package semantic

import "testing"

func TestGenericConstraintSetFingerprintIsStableAndOrderIndependent(t *testing.T) {
	first := NewGenericConstraintSet()
	second := NewGenericConstraintSet()
	if err := first.AddLowerBoundAt("T", primitive("number"), "argument"); err != nil { t.Fatal(err) }
	if err := first.AddUpperBoundAt("T", AnyType(), "return"); err != nil { t.Fatal(err) }
	if err := first.AddSubtypeRelation("T", "U"); err != nil { t.Fatal(err) }

	if err := second.AddSubtypeRelation("T", "U"); err != nil { t.Fatal(err) }
	if err := second.AddUpperBoundAt("T", AnyType(), "return"); err != nil { t.Fatal(err) }
	if err := second.AddLowerBoundAt("T", primitive("number"), "argument"); err != nil { t.Fatal(err) }

	if got, want := first.Fingerprint(), second.Fingerprint(); got != want {
		t.Fatalf("equivalent insertion orders fingerprint differently: %s != %s", got, want)
	}
	if got := first.Fingerprint(); len(got) != 64 {
		t.Fatalf("Fingerprint() length = %d, want 64 hex characters", len(got))
	}
}

func TestGenericConstraintSetFingerprintTracksBoundsRelationsAndProvenance(t *testing.T) {
	base := NewGenericConstraintSet()
	if err := base.AddLowerBoundAt("T", primitive("number"), "argument"); err != nil { t.Fatal(err) }
	fingerprint := base.Fingerprint()

	withUpper := base.Clone()
	if err := withUpper.AddUpperBound("T", AnyType()); err != nil { t.Fatal(err) }
	if withUpper.Fingerprint() == fingerprint { t.Fatal("upper-bound change did not change fingerprint") }

	withRelation := base.Clone()
	if err := withRelation.AddSubtypeRelation("T", "U"); err != nil { t.Fatal(err) }
	if withRelation.Fingerprint() == fingerprint { t.Fatal("relation change did not change fingerprint") }

	withSource := base.Clone()
	if err := withSource.AddLowerBoundAt("T", primitive("number"), "different.argument"); err != nil { t.Fatal(err) }
	if withSource.Fingerprint() == fingerprint { t.Fatal("provenance change did not change fingerprint") }

	withLower := base.Clone()
	if err := withLower.AddLowerBound("T", primitive("text")); err != nil { t.Fatal(err) }
	if withLower.Fingerprint() == fingerprint { t.Fatal("lower-bound change did not change fingerprint") }
}

func TestGenericConstraintSetFingerprintDoesNotMutateAndHandlesNil(t *testing.T) {
	var nilSet *GenericConstraintSet
	empty := NewGenericConstraintSet()
	if nilSet.Fingerprint() != empty.Fingerprint() {
		t.Fatal("nil and empty constraint sets should have the same fingerprint")
	}
	if err := empty.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	before := empty.Clone()
	_ = empty.Fingerprint()
	if got, want := empty.Fingerprint(), before.Fingerprint(); got != want {
		t.Fatalf("Fingerprint() mutated set: %s != %s", got, want)
	}
}

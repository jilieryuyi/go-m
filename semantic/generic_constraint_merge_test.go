package semantic

import "testing"

func TestGenericConstraintSetMergeCopiesBoundsRelationsAndProvenance(t *testing.T) {
	left := NewGenericConstraintSet()
	if err := left.AddLowerBoundAt("T", primitive("number"), "left.argument"); err != nil { t.Fatal(err) }
	right := NewGenericConstraintSet()
	if err := right.AddLowerBoundAt("U", primitive("number"), "right.callback"); err != nil { t.Fatal(err) }
	if err := right.AddUpperBoundAt("T", AnyType(), "right.return"); err != nil { t.Fatal(err) }
	if err := right.AddSubtypeRelation("U", "T"); err != nil { t.Fatal(err) }

	if err := left.Merge(right); err != nil { t.Fatalf("Merge() error = %v", err) }
	if got := left.lowerSources["U"][primitive("number").String()]; got != "right.callback" {
		t.Fatalf("merged lower provenance = %q, want right.callback", got)
	}
	if got := left.upperSources["T"][AnyType().String()]; got != "right.return" {
		t.Fatalf("merged upper provenance = %q, want right.return", got)
	}
	if len(left.relations) != 1 || left.relations[0] != (GenericTypeRelation{Sub:"U", Super:"T"}) {
		t.Fatalf("merged relations = %#v", left.relations)
	}
	if _, err := left.Solve(); err != nil { t.Fatalf("merged Solve() error = %v", err) }

	// Later source mutations must not alter the merged receiver.
	if err := right.AddLowerBoundAt("V", primitive("text"), "later.source"); err != nil { t.Fatal(err) }
	if _, ok := left.variables["V"]; ok { t.Fatal("source mutation leaked into receiver") }
}

func TestGenericConstraintSetMergeIsAtomicOnInvalidRelation(t *testing.T) {
	receiver := NewGenericConstraintSet()
	if err := receiver.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	before := receiver.Clone()
	other := NewGenericConstraintSet()
	other.variables["U"] = genericVariableBounds{lower: []Type{primitive("text")}}
	other.relations = []GenericTypeRelation{{Sub:"U", Super:" "}}

	if err := receiver.Merge(other); err == nil {
		t.Fatal("Merge() error = nil, want invalid relation error")
	}
	if len(receiver.variables) != len(before.variables) || len(receiver.relations) != len(before.relations) {
		t.Fatalf("receiver changed after failed Merge(): %#v", receiver)
	}
	if got := receiver.variables["T"].lower[0].String(); got != primitive("number").String() {
		t.Fatalf("receiver T lower bound = %q, want number", got)
	}
	if _, ok := receiver.variables["U"]; ok { t.Fatal("partial U bound leaked after failed merge") }
}

func TestGenericConstraintSetMergeNilContracts(t *testing.T) {
	var nilReceiver *GenericConstraintSet
	if err := nilReceiver.Merge(NewGenericConstraintSet()); err == nil {
		t.Fatal("nil receiver Merge() error = nil")
	}
	receiver := NewGenericConstraintSet()
	if err := receiver.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := receiver.Merge(nil); err != nil { t.Fatalf("Merge(nil) error = %v", err) }
	if len(receiver.variables) != 1 { t.Fatalf("Merge(nil) changed receiver: %#v", receiver) }
}

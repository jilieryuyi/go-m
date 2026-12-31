package semantic

import (
	"bytes"
	"testing"
)

func recursiveConstraintFixture(value Type) Type {
	root := Type{Kind: TypeRecord, Open: true}
	root.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &root}},
		{Name: "value", Type: value},
	}
	return root
}

func TestTypeFingerprintIsStableAcrossRecursiveGraphAllocations(t *testing.T) {
	left := recursiveConstraintFixture(primitive("number"))
	right := recursiveConstraintFixture(primitive("number"))
	if !bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right)) {
		t.Fatal("equivalent recursive graphs produced different fingerprints")
	}
	if !TypesEqual(left, right) {
		t.Fatal("independently allocated fixtures should be structurally equal")
	}
}

func TestTypeFingerprintCanonicalizesRecursiveRecordFieldOrder(t *testing.T) {
	left := recursiveConstraintFixture(primitive("number"))
	right := Type{Kind: TypeRecord, Open: true}
	right.Fields = []TypeField{
		{Name: "value", Type: primitive("number")},
		{Name: "next", Type: Type{Kind: TypeList, Item: &right}},
	}
	if !bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right)) {
		t.Fatal("record field order changed recursive fingerprint")
	}
}

func TestTypeFingerprintDistinguishesRecursiveAndAcyclicTypes(t *testing.T) {
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	acyclic := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeList, Item: typePointer(primitive("number"))})}
	if bytes.Equal(encodeTypeFingerprint(recursive), encodeTypeFingerprint(acyclic)) {
		t.Fatal("recursive and acyclic types unexpectedly share a fingerprint")
	}
}

func TestGenericConstraintSetRejectsRecursiveBoundsAtomically(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil {
		t.Fatalf("add initial bound: %v", err)
	}
	before := constraints.Fingerprint()
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	if err := constraints.AddLowerBoundAt("T", recursive, "parameter.value"); err == nil {
		t.Fatal("recursive lower bound should be rejected by finite-tree bound store")
	}
	if got := constraints.Fingerprint(); got != before {
		t.Fatal("rejected recursive bound mutated constraint fingerprint")
	}
}

func TestGenericConstraintMergeRejectsRecursiveBoundsAtomically(t *testing.T) {
	target := NewGenericConstraintSet()
	if err := target.AddLowerBound("T", primitive("number")); err != nil {
		t.Fatal(err)
	}
	before := target.Fingerprint()
	source := NewGenericConstraintSet()
	recursive := Type{Kind: TypeRecord, Open: true}
	recursive.Fields = []TypeField{{Name: "self", Type: Type{Kind: TypeList, Item: &recursive}}}
	// Build a malformed source through its internal storage to verify Merge's
	// atomic validation boundary, independent of AddLowerBound's own guard.
	source.variables["T"] = genericVariableBounds{lower: []Type{recursive}}
	if err := target.Merge(source); err == nil {
		t.Fatal("merge should reject recursive bound")
	}
	if got := target.Fingerprint(); got != before {
		t.Fatal("failed merge mutated target constraint set")
	}
}


func TestTypeFingerprintDistinguishesRecursiveBackReferenceTargets(t *testing.T) {
	// Both graphs have the same two-node prefix. The first closes the cycle
	// back to the root; the second closes it at the child node itself.
	rootCycle := Type{Kind: TypeList}
	rootCycleChild := Type{Kind: TypeList}
	rootCycle.Item = &rootCycleChild
	rootCycleChild.Item = &rootCycle

	childCycle := Type{Kind: TypeList}
	childCycleChild := Type{Kind: TypeList}
	childCycle.Item = &childCycleChild
	childCycleChild.Item = &childCycleChild

	if bytes.Equal(encodeTypeFingerprint(rootCycle), encodeTypeFingerprint(childCycle)) {
		t.Fatal("different recursive back-reference targets shared a fingerprint")
	}
}


func TestTypesEqualAndFingerprintAgreeOnRecursiveCycleTopology(t *testing.T) {
	oneNode := Type{Kind: TypeList}
	oneNode.Item = &oneNode

	twoNodeA := Type{Kind: TypeList}
	twoNodeB := Type{Kind: TypeList}
	twoNodeA.Item = &twoNodeB
	twoNodeB.Item = &twoNodeA

	if bytes.Equal(encodeTypeFingerprint(oneNode), encodeTypeFingerprint(twoNodeA)) {
		t.Fatal("different recursive pointer topologies unexpectedly share a fingerprint")
	}
	if TypesEqual(oneNode, twoNodeA) {
		t.Fatal("structural equality must agree with the topology-sensitive recursive fingerprint")
	}
}

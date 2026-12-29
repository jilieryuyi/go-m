package semantic

import (
	"bytes"
	"testing"
)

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
	if len(left.relations) != 1 ||
		left.relations[0].Sub != "U" || left.relations[0].Super != "T" || left.relations[0].ID == "" {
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


func TestGenericConstraintSetMergeIsCommutativeAssociativeAndIdempotent(t *testing.T) {
	build := func(index int) *GenericConstraintSet {
		set := NewGenericConstraintSet()
		switch index {
		case 0:
			_ = set.AddLowerBoundAt("T", primitive("number"), "arg.number")
			_ = set.AddUpperBoundAt("T", AnyType(), "return.any")
			_ = set.AddSubtypeRelation("T", "U")
		case 1:
			_ = set.AddLowerBoundAt("T", primitive("text"), "arg.text")
			_ = set.AddUpperBoundAt("U", AnyType(), "callback.any")
			_ = set.AddSubtypeRelation("U", "V")
		case 2:
			_ = set.AddLowerBoundAt("V", primitive("logical"), "nested.result")
			_ = set.AddUpperBoundAt("T", AnyType(), "second.return")
			_ = set.AddSubtypeRelation("V", "T")
		}
		return set
	}
	merge := func(left, right *GenericConstraintSet) *GenericConstraintSet {
		result := left.Clone()
		if err := result.Merge(right); err != nil { t.Fatalf("Merge() error = %v", err) }
		return result
	}
	a, b, c := build(0), build(1), build(2)

	ab, ba := merge(a, b), merge(b, a)
	if ab.Fingerprint() != ba.Fingerprint() {
		t.Fatalf("Merge is not commutative: %s != %s", ab.Fingerprint(), ba.Fingerprint())
	}
	aa := merge(a, a)
	if aa.Fingerprint() != a.Fingerprint() {
		t.Fatalf("Merge is not idempotent: %s != %s", aa.Fingerprint(), a.Fingerprint())
	}
	left := merge(merge(a, b), c)
	right := merge(a, merge(b, c))
	if left.Fingerprint() != right.Fingerprint() {
		t.Fatalf("Merge is not associative: %s != %s", left.Fingerprint(), right.Fingerprint())
	}
	leftResult, leftErr := left.Solve()
	rightResult, rightErr := right.Solve()
	if (leftErr == nil) != (rightErr == nil) {
		t.Fatalf("associative merge changed solve success: left=%v right=%v", leftErr, rightErr)
	}
	if leftErr != nil && leftErr.Error() != rightErr.Error() {
		t.Fatalf("associative merge changed diagnostic:\nleft: %v\nright: %v", leftErr, rightErr)
	}
	if leftErr == nil {
		for name, typ := range leftResult {
			if other, ok := rightResult[name]; !ok || !IsAssignable(typ, other) || !IsAssignable(other, typ) {
				t.Fatalf("associative merge changed %s: %s vs %s", name, typ, other)
			}
		}
	}
}

func TestGenericConstraintSetMergeCanonicalizesEquivalentFunctionBoundsAndProvenance(t *testing.T) {
	functionBound := func(parameterName string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: primitive("number")}},
			Return: typePointer(primitive("text")),
		}
	}
	build := func(parameterName, source string) *GenericConstraintSet {
		set := NewGenericConstraintSet()
		if err := set.AddLowerBoundAt("T", functionBound(parameterName), source); err != nil {
			t.Fatalf("AddLowerBoundAt(%q): %v", source, err)
		}
		return set
	}
	assertMerged := func(name string, merged *GenericConstraintSet) {
		t.Helper()
		bounds := merged.variables["T"].lower
		if len(bounds) != 1 {
			t.Fatalf("%s lower-bound count = %d, want 1", name, len(bounds))
		}
		if got, want := bounds[0].String(), functionBound("alpha").String(); got != want {
			t.Fatalf("%s representative = %q, want canonical %q", name, got, want)
		}
		if got, want := merged.lowerSources["T"][bounds[0].String()], "argument.alpha; argument.zeta"; got != want {
			t.Fatalf("%s provenance = %q, want %q", name, got, want)
		}
	}

	alpha := build("alpha", "argument.alpha")
	zeta := build("zeta", "argument.zeta")

	alphaThenZeta := alpha.Clone()
	if err := alphaThenZeta.Merge(zeta); err != nil {
		t.Fatalf("alpha.Merge(zeta): %v", err)
	}
	zetaThenAlpha := zeta.Clone()
	if err := zetaThenAlpha.Merge(alpha); err != nil {
		t.Fatalf("zeta.Merge(alpha): %v", err)
	}

	assertMerged("alpha then zeta", alphaThenZeta)
	assertMerged("zeta then alpha", zetaThenAlpha)
	if got, want := alphaThenZeta.Fingerprint(), zetaThenAlpha.Fingerprint(); got != want {
		t.Fatalf("merge order changed fingerprint: %s != %s", got, want)
	}

	// Upper-bound provenance uses the same structural representative rules.
	upperAlpha := NewGenericConstraintSet()
	if err := upperAlpha.AddUpperBoundAt("T", functionBound("alpha"), "return.alpha"); err != nil { t.Fatal(err) }
	upperZeta := NewGenericConstraintSet()
	if err := upperZeta.AddUpperBoundAt("T", functionBound("zeta"), "return.zeta"); err != nil { t.Fatal(err) }
	upperForward := upperAlpha.Clone()
	if err := upperForward.Merge(upperZeta); err != nil { t.Fatalf("upperAlpha.Merge(upperZeta): %v", err) }
	upperReverse := upperZeta.Clone()
	if err := upperReverse.Merge(upperAlpha); err != nil { t.Fatalf("upperZeta.Merge(upperAlpha): %v", err) }
	for name, merged := range map[string]*GenericConstraintSet{"forward": upperForward, "reverse": upperReverse} {
		bounds := merged.variables["T"].upper
		if len(bounds) != 1 { t.Fatalf("%s upper-bound count = %d, want 1", name, len(bounds)) }
		if got, want := bounds[0].String(), functionBound("alpha").String(); got != want {
			t.Fatalf("%s upper representative = %q, want %q", name, got, want)
		}
		if got, want := merged.upperSources["T"][bounds[0].String()], "return.alpha; return.zeta"; got != want {
			t.Fatalf("%s upper provenance = %q, want %q", name, got, want)
		}
	}
	if upperForward.Fingerprint() != upperReverse.Fingerprint() {
		t.Fatal("upper-bound merge order changed fingerprint")
	}
}


func TestGenericConstraintSetMergeCanonicalizesEquivalentRecordBoundsAndProvenance(t *testing.T) {
	record := func(reverse bool) Type {
		fields := []TypeField{
			{Name: "alpha", Type: primitive("text"), Optional: true},
			{Name: "zeta", Type: primitive("number")},
		}
		if reverse {
			fields[0], fields[1] = fields[1], fields[0]
		}
		return Type{Kind: TypeRecord, Open: true, Fields: fields}
	}
	build := func(reverse bool, source string) *GenericConstraintSet {
		set := NewGenericConstraintSet()
		if err := set.AddLowerBoundAt("T", record(reverse), source); err != nil {
			t.Fatalf("AddLowerBoundAt(%q): %v", source, err)
		}
		return set
	}
	forward := build(false, "argument.alpha")
	if err := forward.Merge(build(true, "argument.zeta")); err != nil {
		t.Fatal(err)
	}
	reverse := build(true, "argument.zeta")
	if err := reverse.Merge(build(false, "argument.alpha")); err != nil {
		t.Fatal(err)
	}

	for name, merged := range map[string]*GenericConstraintSet{"forward": forward, "reverse": reverse} {
		bounds := merged.variables["T"].lower
		if len(bounds) != 1 {
			t.Fatalf("%s lower-bound count = %d, want 1", name, len(bounds))
		}
		if got, want := merged.lowerSources["T"][bounds[0].String()], "argument.alpha; argument.zeta"; got != want {
			t.Fatalf("%s provenance = %q, want %q", name, got, want)
		}
		if got, want := encodeTypeFingerprint(bounds[0]), encodeTypeFingerprint(record(false)); !bytes.Equal(got, want) {
			t.Fatalf("%s representative has different structural fingerprint", name)
		}
	}
	if forward.Fingerprint() != reverse.Fingerprint() {
		t.Fatal("record field order or merge order changed the constraint fingerprint")
	}
}


func TestGenericConstraintSetMergeCanonicalizesNestedTableRecordBounds(t *testing.T) {
	nestedRecord := func(reverse bool) Type {
		fields := []TypeField{
			{Name: "code", Type: primitive("number")},
			{Name: "label", Type: primitive("text"), Optional: true},
		}
		if reverse {
			fields[0], fields[1] = fields[1], fields[0]
		}
		return Type{Kind: TypeRecord, Fields: fields}
	}
	table := func(reverse bool) Type {
		row := Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "metadata", Type: nestedRecord(reverse)},
			{Name: "value", Type: primitive("logical")},
		}}
		if reverse {
			row.Fields[0], row.Fields[1] = row.Fields[1], row.Fields[0]
		}
		return Type{Kind: TypeTable, Row: &row}
	}
	build := func(reverse bool, source string) *GenericConstraintSet {
		set := NewGenericConstraintSet()
		if err := set.AddUpperBoundAt("T", table(reverse), source); err != nil {
			t.Fatalf("AddUpperBoundAt(%q): %v", source, err)
		}
		return set
	}

	forward := build(false, "return.forward")
	if err := forward.Merge(build(true, "return.reverse")); err != nil {
		t.Fatal(err)
	}
	reverse := build(true, "return.reverse")
	if err := reverse.Merge(build(false, "return.forward")); err != nil {
		t.Fatal(err)
	}
	for name, merged := range map[string]*GenericConstraintSet{"forward": forward, "reverse": reverse} {
		bounds := merged.variables["T"].upper
		if len(bounds) != 1 {
			t.Fatalf("%s upper-bound count = %d, want 1", name, len(bounds))
		}
		if got, want := merged.upperSources["T"][bounds[0].String()], "return.forward; return.reverse"; got != want {
			t.Fatalf("%s provenance = %q, want %q", name, got, want)
		}
		if got, want := encodeTypeFingerprint(bounds[0]), encodeTypeFingerprint(table(false)); !bytes.Equal(got, want) {
			t.Fatalf("%s nested table/record representative changed structural identity", name)
		}
	}
	if forward.Fingerprint() != reverse.Fingerprint() {
		t.Fatal("nested record field order or merge order changed constraint fingerprint")
	}
}

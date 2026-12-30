package semantic

import (
	"bytes"
	"fmt"
	"testing"
)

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


func TestTypeFingerprintDistinguishesStructuralMetadata(t *testing.T) {
	number := primitive("number")
	cases := []struct {
		name string
		left Type
		right Type
	}{
		{name: "record optionality", left: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: number}}}, right: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: number, Optional: true}}}},
		{name: "record openness", left: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: number}}}, right: Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: number}}, Open: true}},
		{name: "function optionality", left: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: number}}, Return: typePointer(number)}, right: Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{{Name: "x", Type: number, Optional: true}}, Return: typePointer(number)}},
		{name: "nil versus explicit unknown", left: Type{Kind: TypeList}, right: Type{Kind: TypeList, Item: typePointer(UnknownType())}},
		{name: "primitive name", left: primitive("number"), right: primitive("text")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if bytes.Equal(encodeTypeFingerprint(test.left), encodeTypeFingerprint(test.right)) {
				t.Fatal("different type structures produced the same fingerprint")
			}
		})
	}
}

func TestTypeFingerprintHandlesCyclesWithoutPointerIdentity(t *testing.T) {
	first := Type{Kind: TypeList}
	first.Item = &first
	second := Type{Kind: TypeList}
	second.Item = &second
	if !bytes.Equal(encodeTypeFingerprint(first), encodeTypeFingerprint(second)) {
		t.Fatal("equivalent recursive shapes should have stable fingerprints")
	}
	different := Type{Kind: TypeRecord}
	different.Fields = []TypeField{{Name: "self", Type: Type{Kind: TypeList, Item: &different}}}
	if bytes.Equal(encodeTypeFingerprint(first), encodeTypeFingerprint(different)) {
		t.Fatal("different recursive shapes produced the same fingerprint")
	}
}

func TestGenericConstraintFingerprintUsesStructuralTypeEncoding(t *testing.T) {
	first := NewGenericConstraintSet()
	second := NewGenericConstraintSet()
	firstBound := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: primitive("number")}}}
	secondBound := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "x", Type: primitive("number"), Optional: true}}}
	if err := first.AddLowerBoundAt("T", firstBound, "source"); err != nil { t.Fatal(err) }
	if err := second.AddLowerBoundAt("T", secondBound, "source"); err != nil { t.Fatal(err) }
	if first.Fingerprint() == second.Fingerprint() {
		t.Fatal("optional field metadata was lost from constraint fingerprint")
	}
}


func TestTypeFingerprintEncodingIsDeterministicForSharedSubtrees(t *testing.T) {
	shared := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "value", Type: primitive("number")}}}
	typ := Type{Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "left", Type: Type{Kind: TypeList, Item: &shared}},
			{Name: "right", Type: Type{Kind: TypeList, Item: &shared}},
		},
		Return: typePointer(shared),
	}
	first := encodeTypeFingerprint(typ)
	second := encodeTypeFingerprint(typ)
	if !bytes.Equal(first, second) {
		t.Fatal("encoding changed between repeated calls")
	}
	first[0] ^= 0xff
	third := encodeTypeFingerprint(typ)
	if bytes.Equal(first, third) {
		t.Fatal("returned encoding unexpectedly aliases the source type or a later encoding")
	}
}


func TestTypeFingerprintIgnoresFunctionParameterNames(t *testing.T) {
	left := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "leftName", Type: primitive("number")},
			{Name: "leftOptional", Type: primitive("text"), Optional: true},
		},
		Return: typePointer(primitive("logical")),
	}
	right := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{
			{Name: "rightName", Type: primitive("number")},
			{Name: "rightOptional", Type: primitive("text"), Optional: true},
		},
		Return: typePointer(primitive("logical")),
	}
	if !bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right)) {
		t.Fatal("function type fingerprints must ignore formal parameter names")
	}
}


func TestTypeFingerprintCanonicalizesOptionalParameterDomains(t *testing.T) {
	number := primitive("number")
	optionalNumber := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: number, Optional: true}},
		Return: typePointer(primitive("text")),
	}
	optionalNullableNumber := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "value", Type: NullableType(number), Optional: true}},
		Return: typePointer(primitive("text")),
	}
	if !bytes.Equal(encodeTypeFingerprint(optionalNumber), encodeTypeFingerprint(optionalNullableNumber)) {
		t.Fatal("optional parameter fingerprint must encode its effective nullable domain")
	}
	if optionalNumber.String() != optionalNullableNumber.String() {
		t.Fatalf("equivalent optional parameter types render differently: %s != %s", optionalNumber, optionalNullableNumber)
	}
}

func TestGenericConstraintFingerprintIgnoresFunctionParameterNames(t *testing.T) {
	left := NewGenericConstraintSet()
	right := NewGenericConstraintSet()
	leftBound := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "left", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	rightBound := Type{
		Kind: TypeFunction,
		Parameters: []FunctionTypeParameter{{Name: "right", Type: primitive("number")}},
		Return: typePointer(primitive("text")),
	}
	if err := left.AddLowerBound("T", leftBound); err != nil { t.Fatal(err) }
	if err := right.AddLowerBound("T", rightBound); err != nil { t.Fatal(err) }
	if left.Fingerprint() != right.Fingerprint() {
		t.Fatal("generic constraint cache identity must ignore function formal parameter names")
	}
}


func TestGenericConstraintFingerprintCanonicalizesEquivalentBoundsAndMergesSources(t *testing.T) {
	functionBound := func(parameterName string) Type {
		return Type{
			Kind: TypeFunction,
			Parameters: []FunctionTypeParameter{{Name: parameterName, Type: primitive("number")}},
			Return: typePointer(primitive("text")),
		}
	}
	first := NewGenericConstraintSet()
	if err := first.AddLowerBoundAt("T", functionBound("left"), "argument.left"); err != nil { t.Fatal(err) }
	if err := first.AddLowerBoundAt("T", functionBound("right"), "argument.right"); err != nil { t.Fatal(err) }

	second := NewGenericConstraintSet()
	if err := second.AddLowerBoundAt("T", functionBound("right"), "argument.right"); err != nil { t.Fatal(err) }
	if err := second.AddLowerBoundAt("T", functionBound("left"), "argument.left"); err != nil { t.Fatal(err) }

	if got, want := first.Fingerprint(), second.Fingerprint(); got != want {
		t.Fatalf("equivalent bound sets with reversed insertion order differ: %s != %s", got, want)
	}

	single := NewGenericConstraintSet()
	if err := single.AddLowerBoundAt("T", functionBound("canonical"), "argument.left"); err != nil { t.Fatal(err) }
	if single.Fingerprint() == first.Fingerprint() {
		t.Fatal("canonical deduplication discarded distinct provenance paths")
	}

	cache := NewGenericInferenceCache()
	cache.Store(first, map[string]Type{"T": functionBound("cached")})
	if _, ok := cache.Get(second); !ok {
		t.Fatal("cache missed a structurally equivalent generic constraint set")
	}
	if stats := cache.Stats(); stats.Hits != 1 {
		t.Fatalf("cache hits = %d, want 1", stats.Hits)
	}
}


func TestTypeFingerprintIgnoresRecordFieldDeclarationOrder(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	left := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "zeta", Type: number, Optional: true},
		{Name: "alpha", Type: textType},
	}}
	right := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "alpha", Type: textType},
		{Name: "zeta", Type: number, Optional: true},
	}}
	if !bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right)) {
		t.Fatal("record field declaration order must not affect structural fingerprint")
	}
}

func TestGenericConstraintFingerprintIgnoresRecordFieldDeclarationOrder(t *testing.T) {
	left := NewGenericConstraintSet()
	right := NewGenericConstraintSet()
	leftRecord := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "zeta", Type: primitive("number"), Optional: true},
		{Name: "alpha", Type: primitive("text")},
	}}
	rightRecord := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "alpha", Type: primitive("text")},
		{Name: "zeta", Type: primitive("number"), Optional: true},
	}}
	if err := left.AddLowerBoundAt("T", leftRecord, "argument.record"); err != nil { t.Fatal(err) }
	if err := right.AddLowerBoundAt("T", rightRecord, "argument.record"); err != nil { t.Fatal(err) }
	if left.Fingerprint() != right.Fingerprint() {
		t.Fatal("equivalent record evidence should produce the same constraint fingerprint")
	}

	cache := NewGenericInferenceCache()
	cache.Store(left, map[string]Type{"T": leftRecord})
	if _, ok := cache.Get(right); !ok {
		t.Fatal("generic inference cache missed reordered but equivalent record evidence")
	}
}


func FuzzTypeFingerprintRecordFieldOrder(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3})
	f.Add([]byte{3, 3, 1, 0, 2})
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, choices []byte) {
		if len(choices) > 64 { choices = choices[:64] }
		fields := make([]TypeField, len(choices))
		for index, choice := range choices {
			fieldType := primitive("number")
			switch choice % 3 {
			case 1:
				fieldType = primitive("text")
			case 2:
				fieldType = primitive("logical")
			}
			fields[index] = TypeField{
				Name: fmt.Sprintf("field_%03d", index),
				Type: fieldType,
				Optional: choice&4 != 0,
			}
		}
		forward := Type{Kind: TypeRecord, Open: true, Fields: fields}
		reversedFields := make([]TypeField, len(fields))
		for index := range fields {
			reversedFields[len(fields)-1-index] = fields[index]
		}
		reversed := Type{Kind: TypeRecord, Open: true, Fields: reversedFields}
		if !bytes.Equal(encodeTypeFingerprint(forward), encodeTypeFingerprint(reversed)) {
			t.Fatal("permuting record fields changed the canonical fingerprint")
		}
	})
}

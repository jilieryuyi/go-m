package semantic

import (
	"bytes"
	"testing"
)

// recursiveBranchesFixture builds the same named recursive branches in the
// requested declaration order. Each branch points back to the root record.
func recursiveBranchesFixture(order ...string) Type {
	root := Type{Kind: TypeRecord, Open: true}
	for _, name := range order {
		root.Fields = append(root.Fields, TypeField{
			Name: name,
			Type: Type{Kind: TypeList, Item: &root},
		})
	}
	return root
}

func assertTypeIdentityContract(t *testing.T, left, right Type, wantEqual bool) {
	t.Helper()
	equal := TypesEqual(left, right)
	fingerprintsEqual := bytes.Equal(encodeTypeFingerprint(left), encodeTypeFingerprint(right))
	keysEqual := genericInstantiationKey(left, nil) == genericInstantiationKey(right, nil)
	if equal != wantEqual {
		t.Fatalf("TypesEqual() = %v, want %v", equal, wantEqual)
	}
	if fingerprintsEqual != wantEqual {
		t.Fatalf("fingerprint equality = %v, want %v", fingerprintsEqual, wantEqual)
	}
	if keysEqual != wantEqual {
		t.Fatalf("generic cache key equality = %v, want %v", keysEqual, wantEqual)
	}
}

func TestTypeIdentityCanonicalizesRecursiveBranchesAcrossFieldOrder(t *testing.T) {
	left := recursiveBranchesFixture("zeta", "alpha", "middle")
	right := recursiveBranchesFixture("middle", "zeta", "alpha")
	assertTypeIdentityContract(t, left, right, true)
}

func TestTypeIdentityIgnoresSharedAcyclicPointerReuse(t *testing.T) {
	shared := primitive("number")
	left := Type{Kind: TypeTable, Row: &shared, Item: &shared}

	row := primitive("number")
	item := primitive("number")
	right := Type{Kind: TypeTable, Row: &row, Item: &item}

	assertTypeIdentityContract(t, left, right, true)
}

func TestTypeIdentityPreservesRecursiveBackReferenceDifferences(t *testing.T) {
	self := Type{Kind: TypeList}
	self.Item = &self

	first := Type{Kind: TypeList}
	second := Type{Kind: TypeList}
	first.Item = &second
	second.Item = &first

	assertTypeIdentityContract(t, self, first, false)
}

func TestGenericInstantiationCacheReusesCanonicalRecursiveSignature(t *testing.T) {
	left := recursiveBranchesFixture("b", "a")
	right := recursiveBranchesFixture("a", "b")
	cache := NewGenericInstantiationCache()
	cache.Store(left, nil, primitive("text"))

	got, ok := cache.Get(right, nil)
	if !ok {
		t.Fatal("canonical recursive signature should hit the generic cache")
	}
	if !TypesEqual(got, primitive("text")) {
		t.Fatalf("cached value = %v, want text", got)
	}
}


func TestTypeIdentityRejectsOutOfRangeTypeKinds(t *testing.T) {
	invalid := Type{Kind: TypeKind(255), Name: "opaque"}
	valid := Type{Kind: TypeNever}
	if TypesEqual(invalid, invalid) {
		t.Fatal("out-of-range type kinds must not compare equal, even to themselves")
	}
	if TypesEqual(invalid, valid) {
		t.Fatal("out-of-range type kind must not compare equal to a valid kind")
	}
	// Fingerprinting and cache-key construction remain total for unchecked
	// descriptors; they must not panic or alias the valid descriptor.
	invalidKey := genericInstantiationKey(invalid, nil)
	validKey := genericInstantiationKey(valid, nil)
	if invalidKey == validKey {
		t.Fatal("out-of-range kind unexpectedly aliases a valid type cache key")
	}
}

func TestTypeIdentityKeepsMalformedDuplicateFieldShapesDistinct(t *testing.T) {
	left := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "x", Type: primitive("number")},
		{Name: "x", Type: primitive("text")},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "x", Type: primitive("text")},
		{Name: "x", Type: primitive("number")},
	}}
	if TypesEqual(left, right) {
		t.Fatal("duplicate record fields must remain invalid for structural equality")
	}
	if genericInstantiationKey(left, nil) == genericInstantiationKey(right, nil) {
		t.Fatal("reordered malformed duplicate fields must not alias in the generic cache")
	}
}

func TestTypeIdentityDistinguishesUnknownFunctionParameterFromNoParameter(t *testing.T) {
	withUnknownParameter := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: UnknownType()},
	}}
	withoutParameter := Type{Kind: TypeFunction}
	if TypesEqual(withUnknownParameter, withoutParameter) {
		t.Fatal("an unknown-typed parameter is not the same as an absent parameter")
	}
	if genericInstantiationKey(withUnknownParameter, nil) == genericInstantiationKey(withoutParameter, nil) {
		t.Fatal("function parameter arity must participate in cache identity")
	}
}


func TestTypeFingerprintHandlesDeeplyNestedTypesWithoutRecursion(t *testing.T) {
	const depth = 20000
	var nested Type = primitive("number")
	for index := 0; index < depth; index++ {
		nested = Type{Kind: TypeList, Item: typePointer(nested)}
	}
	encoded := encodeTypeFingerprint(nested)
	if len(encoded) == 0 {
		t.Fatal("deep type fingerprint must not be empty")
	}
	if !bytes.Equal(encoded, encodeTypeFingerprint(nested)) {
		t.Fatal("deep type fingerprint must be deterministic")
	}
}

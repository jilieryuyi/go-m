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

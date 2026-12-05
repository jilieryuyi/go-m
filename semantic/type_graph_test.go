package semantic

import (
	"strings"
	"testing"
)

func TestValidateAcyclicTypeAcceptsTreesAndSharedSubtrees(t *testing.T) {
	shared := Type{Kind: TypeList, Item: typePointer(primitive("number"))}
	source := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: Type{Kind: TypeNullable, Item: &shared}},
		{Name: "right", Type: Type{Kind: TypeTable, Row: &shared}},
	}}
	if err := ValidateAcyclicType(source); err != nil {
		t.Fatalf("shared acyclic subtree rejected: %v", err)
	}
}

func TestValidateAcyclicTypeRejectsRecursivePointerGraph(t *testing.T) {
	recursive := Type{Kind: TypeList}
	recursive.Item = &recursive
	err := ValidateAcyclicType(recursive)
	if err == nil || !strings.Contains(err.Error(), "recursive semantic type") {
		t.Fatalf("expected recursive type error, got %v", err)
	}
}

func TestValidateAcyclicTypeReportsNestedPath(t *testing.T) {
	recursive := Type{Kind: TypeRecord}
	recursive.Row = &recursive
	source := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "input", Type: Type{Kind: TypeTable, Row: &recursive}},
	}}
	err := ValidateAcyclicType(source)
	if err == nil || !strings.Contains(err.Error(), "parameters[0](input)") {
		t.Fatalf("expected nested path in error, got %v", err)
	}
}

func TestSubstituteTypeCheckedRejectsCyclicSourceAndReplacement(t *testing.T) {
	cyclic := Type{Kind: TypeList}
	cyclic.Item = &cyclic
	if _, err := SubstituteTypeChecked(cyclic, nil); err == nil {
		t.Fatal("expected cyclic source to be rejected")
	}
	signature := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	if _, err := SubstituteTypeChecked(signature, map[string]Type{"T": cyclic}); err == nil {
		t.Fatal("expected cyclic replacement to be rejected")
	}
}

func TestInstantiateGenericTypeCheckedMatchesOrdinaryInstantiation(t *testing.T) {
	signature := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}, Return: typePointer(Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})})}
	got, err := InstantiateGenericTypeChecked(signature, map[string]Type{"T": primitive("number")})
	if err != nil { t.Fatal(err) }
	want := InstantiateGenericType(signature, map[string]Type{"T": primitive("number")})
	if got.String() != want.String() { t.Fatalf("checked result %s differs from ordinary result %s", got.String(), want.String()) }
}

func TestInstantiateGenericTypeCachedCheckedRejectsCycles(t *testing.T) {
	cyclic := Type{Kind: TypeList}
	cyclic.Item = &cyclic
	signature := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	cache := NewGenericInstantiationCache()
	if _, err := InstantiateGenericTypeCachedChecked(signature, map[string]Type{"T": cyclic}, cache); err == nil {
		t.Fatal("expected cyclic replacement to be rejected")
	}
	if cache.Len() != 0 {
		t.Fatal("invalid recursive type was inserted into cache")
	}
}

func TestInstantiateGenericTypeCachedCheckedCachesDetachedValidResult(t *testing.T) {
	signature := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	substitution := map[string]Type{"T": Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: primitive("number")},
	}}}
	cache := NewGenericInstantiationCache(4)

	first, err := InstantiateGenericTypeCachedChecked(signature, substitution, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := first.String(), "list<record{id: number}>"; got != want {
		t.Fatalf("first checked instantiation = %q, want %q", got, want)
	}
	first.Item.Fields[0].Name = "mutated"

	second, err := InstantiateGenericTypeCachedChecked(signature, substitution, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := second.String(), "list<record{id: number}>"; got != want {
		t.Fatalf("cached checked instantiation = %q, want %q", got, want)
	}
	stats := cache.Stats()
	if stats.Hits != 1 || stats.Misses != 1 || stats.Entries != 1 {
		t.Fatalf("unexpected cache stats after checked hit: %+v", stats)
	}
}

func TestInstantiateGenericTypeCachedCheckedRejectsCyclicSignatureWithoutCacheMutation(t *testing.T) {
	cyclic := Type{Kind: TypeTable}
	cyclic.Row = &cyclic
	cache := NewGenericInstantiationCache(4)

	if _, err := InstantiateGenericTypeCachedChecked(cyclic, nil, cache); err == nil {
		t.Fatal("expected cyclic signature to be rejected")
	}
	stats := cache.Stats()
	if stats.Entries != 0 || stats.Hits != 0 || stats.Misses != 0 {
		t.Fatalf("invalid signature touched cache: %+v", stats)
	}
}

func TestInstantiateGenericTypeCachedCheckedReportsInvalidReplacementDeterministically(t *testing.T) {
	cycleA := Type{Kind: TypeList}
	cycleA.Item = &cycleA
	cycleB := Type{Kind: TypeTable}
	cycleB.Row = &cycleB
	signature := Type{Kind: TypeVariable, Name: "T"}
	substitution := map[string]Type{"B": cycleB, "A": cycleA}

	for i := 0; i < 20; i++ {
		_, err := InstantiateGenericTypeCachedChecked(signature, substitution, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid replacement for A:") {
			t.Fatalf("iteration %d: expected deterministic A replacement error, got %v", i, err)
		}
	}
}

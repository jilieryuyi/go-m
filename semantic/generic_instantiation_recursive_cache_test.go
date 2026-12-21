package semantic

import "testing"

func TestGenericInstantiationCacheKeysRecursiveSubstitutions(t *testing.T) {
	signature := Type{Kind: TypeVariable, Name: "T"}
	firstSubstitution := Type{Kind: TypeList}
	firstSubstitution.Item = &firstSubstitution
	secondSubstitution := Type{Kind: TypeList}
	secondSubstitution.Item = &secondSubstitution
	cache := NewGenericInstantiationCache(2)
	first := InstantiateGenericTypeCached(signature, map[string]Type{"T": firstSubstitution}, cache)
	if !typeGraphHasCycle(first) {
		t.Fatal("first instantiation lost recursive substitution graph")
	}
	second := InstantiateGenericTypeCached(signature, map[string]Type{"T": secondSubstitution}, cache)
	if !typeGraphHasCycle(second) {
		t.Fatal("cache hit lost recursive substitution graph")
	}
	if stats := cache.Stats(); stats.Misses != 1 || stats.Hits != 1 || stats.Entries != 1 {
		t.Fatalf("recursive substitutions did not share cache identity: %+v", stats)
	}
}

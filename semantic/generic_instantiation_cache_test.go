package semantic

import (
	"sync"
	"testing"
)

func TestGenericInstantiationCacheSeparatesSignaturesAndSubstitutions(t *testing.T) {
	cache := NewGenericInstantiationCache()
	sigA := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	sigB := Type{Kind: TypeNullable, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	number := map[string]Type{"T": primitive("number")}
	text := map[string]Type{"T": primitive("text")}
	cache.Store(sigA, number, primitive("number"))
	if _, ok := cache.Get(sigB, number); ok { t.Fatal("different signatures shared an instantiation entry") }
	if _, ok := cache.Get(sigA, text); ok { t.Fatal("different substitutions shared an instantiation entry") }
	if got, ok := cache.Get(sigA, number); !ok || got.String() != "number" {
		t.Fatalf("expected exact cache hit, got %s, %v", got.String(), ok)
	}
}

func TestGenericInstantiationCacheKeyIgnoresMapInsertionOrder(t *testing.T) {
	cache := NewGenericInstantiationCache()
	signature := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "left", Type: Type{Kind: TypeVariable, Name: "T"}},
		{Name: "right", Type: Type{Kind: TypeVariable, Name: "U"}},
	}}
	first := map[string]Type{"T": primitive("number"), "U": primitive("text")}
	second := map[string]Type{"U": primitive("text"), "T": primitive("number")}
	cache.Store(signature, first, primitive("logical"))
	if _, ok := cache.Get(signature, second); !ok { t.Fatal("map insertion order changed cache identity") }
}

func TestInstantiateGenericTypeCachedCopiesAndReuses(t *testing.T) {
	cache := NewGenericInstantiationCache()
	signature := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}}
	substitution := map[string]Type{"T": Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "id", Type: primitive("number")},
	}}}
	first := InstantiateGenericTypeCached(signature, substitution, cache)
	if first.String() != "record{value: record{id: number}}" { t.Fatalf("unexpected instance: %s", first.String()) }
	first.Fields[0].Type.Fields[0].Name = "corrupted"
	second := InstantiateGenericTypeCached(signature, substitution, cache)
	if second.String() != "record{value: record{id: number}}" { t.Fatalf("cached instance was mutated: %s", second.String()) }
	if stats := cache.Stats(); stats.Misses != 1 || stats.Hits != 1 || stats.Entries != 1 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestGenericInstantiationCacheFIFOAndLifecycle(t *testing.T) {
	cache := NewGenericInstantiationCache(2)
	first := Type{Kind: TypeVariable, Name: "A"}
	second := Type{Kind: TypeVariable, Name: "B"}
	third := Type{Kind: TypeVariable, Name: "C"}
	empty := map[string]Type{}
	cache.Store(first, empty, primitive("number"))
	cache.Store(second, empty, primitive("text"))
	cache.Store(first, empty, primitive("logical"))
	cache.Store(third, empty, primitive("logical"))
	if _, ok := cache.Get(first, empty); ok { t.Fatal("oldest entry was not evicted") }
	if _, ok := cache.Get(second, empty); !ok { t.Fatal("second entry missing") }
	cache.Delete(second, empty)
	if stats := cache.Stats(); stats.Evictions != 1 || stats.Entries != 1 {
		t.Fatalf("unexpected stats after delete: %+v", stats)
	}
	cache.Clear()
	if stats := cache.Stats(); stats.Entries != 0 || stats.Hits != 1 || stats.Misses != 1 {
		t.Fatalf("clear should retain counters: %+v", stats)
	}
}

func TestGenericInstantiationCacheConcurrentAccess(t *testing.T) {
	cache := NewGenericInstantiationCache(8)
	signature := Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "T"})}
	substitution := map[string]Type{"T": primitive("number")}
	var wait sync.WaitGroup
	for worker := 0; worker < 12; worker++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for i := 0; i < 80; i++ {
				_ = InstantiateGenericTypeCached(signature, substitution, cache)
				_, _ = cache.Get(signature, substitution)
			}
		}()
	}
	wait.Wait()
}

func recursiveCacheSignature() Type {
	root := Type{Kind: TypeRecord, Open: true}
	root.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &root}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	return root
}

func TestGenericInstantiationCacheKeysAreStableForEquivalentRecursiveGraphs(t *testing.T) {
	first := recursiveCacheSignature()
	second := recursiveCacheSignature()
	if !TypesEqual(first, second) {
		t.Fatal("independently allocated recursive signatures should be structurally equal")
	}
	if left, right := genericInstantiationKey(first, map[string]Type{"T": primitive("number")}), genericInstantiationKey(second, map[string]Type{"T": primitive("number")}); left != right {
		t.Fatalf("equivalent recursive graphs produced different cache keys: %s != %s", left, right)
	}
}

func TestGenericInstantiationCachePreservesRecursiveInstantiatedGraphs(t *testing.T) {
	signature := recursiveCacheSignature()
	substitution := map[string]Type{"T": primitive("number")}
	cache := NewGenericInstantiationCache(4)
	first := InstantiateGenericTypeCached(signature, substitution, cache)
	if !typeGraphHasCycle(first) {
		t.Fatal("instantiated result lost recursive graph")
	}
	second := InstantiateGenericTypeCached(recursiveCacheSignature(), substitution, cache)
	if !typeGraphHasCycle(second) {
		t.Fatal("cached result lost recursive graph")
	}
	if got := cache.Stats(); got.Misses != 1 || got.Hits != 1 || got.Entries != 1 {
		t.Fatalf("equivalent recursive signature did not reuse cache entry: %+v", got)
	}
	if second.Fields[0].Type.Item == nil || second.Fields[0].Type.Item.Fields[0].Type.Item != second.Fields[0].Type.Item {
		t.Fatal("cached recursive record/list edge was not preserved")
	}
}

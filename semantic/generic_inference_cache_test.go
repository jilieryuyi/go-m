package semantic

import (
	"sync"
	"testing"
)

func TestGenericInferenceCacheCopiesValuesOnStoreAndGet(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	cache := NewGenericInferenceCache()
	source := map[string]Type{"T": primitive("number")}
	cache.Store(constraints, source)
	source["T"] = primitive("text")
	got, ok := cache.Get(constraints)
	if !ok { t.Fatal("Get() did not find stored substitution") }
	if got["T"].String() != primitive("number").String() { t.Fatalf("cached T = %s, want number", got["T"]) }
	got["T"] = primitive("logical")
	again, ok := cache.Get(constraints)
	if !ok { t.Fatal("second Get() did not find entry") }
	if again["T"].String() != primitive("number").String() { t.Fatalf("mutating returned map changed cache: %s", again["T"]) }
}

func TestGenericInferenceCacheUsesCompleteConstraintFingerprint(t *testing.T) {
	cache := NewGenericInferenceCache()
	first := NewGenericConstraintSet()
	if err := first.AddLowerBoundAt("T", primitive("number"), "arg"); err != nil { t.Fatal(err) }
	second := first.Clone()
	if err := second.AddLowerBoundAt("T", primitive("number"), "different.arg"); err != nil { t.Fatal(err) }
	cache.Store(first, map[string]Type{"T": primitive("number")})
	if _, ok := cache.Get(second); ok { t.Fatal("provenance-distinct constraints unexpectedly hit the same cache entry") }
	if got := cache.Len(); got != 1 { t.Fatalf("Len() = %d, want 1", got) }
}

func TestGenericInferenceCacheDeleteClearAndNilSafety(t *testing.T) {
	constraints := NewGenericConstraintSet()
	cache := NewGenericInferenceCache()
	cache.Store(constraints, map[string]Type{})
	if got := cache.Len(); got != 1 { t.Fatalf("Len() = %d, want 1", got) }
	cache.Delete(constraints)
	if got := cache.Len(); got != 0 { t.Fatalf("Len() after Delete = %d, want 0", got) }
	cache.Store(constraints, map[string]Type{})
	cache.Clear()
	if got := cache.Len(); got != 0 { t.Fatalf("Len() after Clear = %d, want 0", got) }
	var nilCache *GenericInferenceCache
	if _, ok := nilCache.Get(constraints); ok { t.Fatal("nil cache Get() hit") }
	nilCache.Store(constraints, nil)
	nilCache.Delete(constraints)
	nilCache.Clear()
	if got := nilCache.Len(); got != 0 { t.Fatalf("nil cache Len() = %d, want 0", got) }
}

func TestGenericInferenceCacheConcurrentAccess(t *testing.T) {
	cache := NewGenericInferenceCache()
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	var wait sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for iteration := 0; iteration < 100; iteration++ {
				cache.Store(constraints, map[string]Type{"T": primitive("number")})
				_, _ = cache.Get(constraints)
				if worker%4 == 0 { cache.Delete(constraints) }
				if worker%8 == 0 { cache.Len() }
			}
		}(worker)
	}
	wait.Wait()
}

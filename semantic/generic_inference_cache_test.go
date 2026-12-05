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

func TestGenericInferenceCacheFIFOEvictionAndStatistics(t *testing.T) {
	cache := NewGenericInferenceCache(2)
	first, second, third := NewGenericConstraintSet(), NewGenericConstraintSet(), NewGenericConstraintSet()
	if err := first.AddLowerBound("T", primitive("number")); err != nil { t.Fatal(err) }
	if err := second.AddLowerBound("T", primitive("text")); err != nil { t.Fatal(err) }
	if err := third.AddLowerBound("T", primitive("logical")); err != nil { t.Fatal(err) }

	cache.Store(first, map[string]Type{"T": primitive("number")})
	cache.Store(second, map[string]Type{"T": primitive("text")})
	cache.Store(first, map[string]Type{"T": primitive("number")}) // replacement must not refresh FIFO position
	cache.Store(third, map[string]Type{"T": primitive("logical")})
	if _, ok := cache.Get(first); ok { t.Fatal("oldest entry was not evicted") }
	if _, ok := cache.Get(second); !ok { t.Fatal("second entry should remain") }
	if _, ok := cache.Get(third); !ok { t.Fatal("new entry should remain") }
	stats := cache.Stats()
	if stats.Hits != 2 || stats.Misses != 1 || stats.Evictions != 1 {
		t.Fatalf("unexpected counters: %+v", stats)
	}
	if stats.Entries != 2 || stats.Capacity != 2 { t.Fatalf("unexpected occupancy: %+v", stats) }
}

func TestGenericInferenceCacheDeleteAndClearKeepFIFOConsistent(t *testing.T) {
	cache := NewGenericInferenceCache(2)
	first, second, third := NewGenericConstraintSet(), NewGenericConstraintSet(), NewGenericConstraintSet()
	_ = first.AddLowerBound("T", primitive("number"))
	_ = second.AddLowerBound("T", primitive("text"))
	_ = third.AddLowerBound("T", primitive("logical"))
	cache.Store(first, nil)
	cache.Store(second, nil)
	cache.Delete(first)
	cache.Store(third, nil)
	if _, ok := cache.Get(second); !ok { t.Fatal("deleting first entry removed second entry") }
	if _, ok := cache.Get(third); !ok { t.Fatal("third entry missing after delete") }
	cache.Clear()
	if stats := cache.Stats(); stats.Entries != 0 || stats.Hits != 1 || stats.Misses != 0 {
		t.Fatalf("Clear should preserve counters and reset occupancy: %+v", stats)
	}
}

func TestGenericInferenceCacheDefaultCapacity(t *testing.T) {
	if got := NewGenericInferenceCache().Stats().Capacity; got != 256 { t.Fatalf("default capacity = %d, want 256", got) }
	if got := NewGenericInferenceCache(0).Stats().Capacity; got != 256 { t.Fatalf("zero capacity fallback = %d, want 256", got) }
}

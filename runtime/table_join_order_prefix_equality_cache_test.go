package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderPrefixEqualityClosureCacheStopsGrowingAtLimit(t *testing.T) {
	cache := make(map[uint64]*joinOrderEqualityClosure)
	predicates := []JoinOrderPredicate{}
	prepared := []joinOrderPredicateKeyPair{}
	for mask := uint64(1); mask <= joinOrderPrefixEqualityClosureCacheMaxEntries+2; mask++ {
		prefix := []int{int(mask % 16)}
		closure, cached := joinOrderPrefixEqualityClosureForMask(cache, mask, prefix, predicates, prepared)
		if closure == nil {
			t.Fatalf("mask %d produced nil closure", mask)
		}
		if cached {
			t.Fatalf("first lookup for mask %d unexpectedly hit cache", mask)
		}
		wantCached := mask <= joinOrderPrefixEqualityClosureCacheMaxEntries
		_, retained := cache[mask]
		if retained != wantCached {
			t.Fatalf("mask %d retained=%v, want %v", mask, retained, wantCached)
		}
	}
	if len(cache) != joinOrderPrefixEqualityClosureCacheMaxEntries {
		t.Fatalf("cache entries=%d, want limit %d", len(cache), joinOrderPrefixEqualityClosureCacheMaxEntries)
	}
	first, cached := joinOrderPrefixEqualityClosureForMask(cache, 1, []int{1}, predicates, prepared)
	if !cached || first != cache[1] {
		t.Fatal("retained prefix closure was not reused")
	}
	uncached, cached := joinOrderPrefixEqualityClosureForMask(cache, joinOrderPrefixEqualityClosureCacheMaxEntries+1,
		[]int{1}, predicates, prepared)
	if cached || uncached == nil {
		t.Fatal("overflow subset should be rebuilt without cache retention")
	}
	if len(cache) != joinOrderPrefixEqualityClosureCacheMaxEntries {
		t.Fatalf("overflow lookup changed cache size to %d", len(cache))
	}
}

func BenchmarkJoinOrderPrefixEqualityClosureCacheBound(b *testing.B) {
	predicates := make([]JoinOrderPredicate, 0)
	prepared := make([]joinOrderPredicateKeyPair, 0)
	for _, subsetCount := range []int{128, 256, 512, 1024} {
		b.Run(fmt.Sprintf("subsets_%04d", subsetCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				cache := make(map[uint64]*joinOrderEqualityClosure)
				for mask := 1; mask <= subsetCount; mask++ {
					joinOrderPrefixEqualityClosureForMask(cache, uint64(mask), []int{mask % 16},
						predicates, prepared)
				}
			}
		})
	}
}

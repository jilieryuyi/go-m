package semantic

import "testing"

// Repeated capacity eviction must not retain every previously consumed FIFO
// slot. This exercises the path that has no explicit Delete/tombstones.
func TestGenericCachesBoundFIFOStorageDuringEvictionChurn(t *testing.T) {
	for _, capacity := range []int{1, 2, 8} {
		t.Run(fmtGenericCacheTestKey(capacity), func(t *testing.T) {
			cache := NewGenericInstantiationCache(capacity)
			empty := map[string]Type{}
			for index := 0; index < 2000; index++ {
				signature := Type{Kind: TypeVariable, Name: fmtGenericCacheTestKey(index)}
				cache.Store(signature, empty, primitive("number"))
				stats := cache.Stats()
				if stats.Entries > capacity {
					t.Fatalf("entries exceeded capacity: %+v", stats)
				}
				if len(cache.order) > capacity+64 {
					t.Fatalf("FIFO storage grew without bound at iteration %d: len=%d head=%d capacity=%d", index, len(cache.order), cache.orderHead, capacity)
				}
				if cache.orderHead > 64 {
					t.Fatalf("consumed prefix was not compacted at iteration %d: head=%d", index, cache.orderHead)
				}
			}
		})
	}
}

// The generic inference cache shares the same FIFO helper and must inherit the
// same bound under pure eviction churn.
func TestGenericInferenceCacheBoundsFIFOStorageDuringEvictionChurn(t *testing.T) {
	for _, capacity := range []int{1, 2, 8} {
		t.Run(fmtGenericCacheTestKey(capacity), func(t *testing.T) {
			cache := NewGenericInferenceCache(capacity)
			for index := 0; index < 2000; index++ {
				constraints := NewGenericConstraintSet()
				if err := constraints.AddLowerBound("T", Type{Kind: TypePrimitive, Name: fmtGenericCacheTestKey(index)}); err != nil {
					t.Fatal(err)
				}
				cache.Store(constraints, map[string]Type{"T": primitive("number")})
				stats := cache.Stats()
				if stats.Entries > capacity {
					t.Fatalf("entries exceeded capacity: %+v", stats)
				}
				if len(cache.order) > capacity+64 {
					t.Fatalf("FIFO storage grew without bound at iteration %d: len=%d head=%d capacity=%d", index, len(cache.order), cache.orderHead, capacity)
				}
				if cache.orderHead > 64 {
					t.Fatalf("consumed prefix was not compacted at iteration %d: head=%d", index, cache.orderHead)
				}
			}
		})
	}
}

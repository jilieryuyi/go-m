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
			for index := 2000 - capacity; index < 2000; index++ {
				signature := Type{Kind: TypeVariable, Name: fmtGenericCacheTestKey(index)}
				if _, ok := cache.Get(signature, empty); !ok {
					t.Fatalf("retained entry %d was lost after compaction", index)
				}
			}
			oldest := Type{Kind: TypeVariable, Name: fmtGenericCacheTestKey(2000 - capacity - 1)}
			if _, ok := cache.Get(oldest, empty); ok {
				t.Fatal("oldest entry survived FIFO eviction")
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
			for index := 2000 - capacity; index < 2000; index++ {
				constraints := NewGenericConstraintSet()
				if err := constraints.AddLowerBound("T", Type{Kind: TypePrimitive, Name: fmtGenericCacheTestKey(index)}); err != nil {
					t.Fatal(err)
				}
				if _, ok := cache.Get(constraints); !ok {
					t.Fatalf("retained inference entry %d was lost after compaction", index)
				}
			}
			oldest := NewGenericConstraintSet()
			if err := oldest.AddLowerBound("T", Type{Kind: TypePrimitive, Name: fmtGenericCacheTestKey(2000 - capacity - 1)}); err != nil {
				t.Fatal(err)
			}
			if _, ok := cache.Get(oldest); ok {
				t.Fatal("oldest inference entry survived FIFO eviction")
			}
		})
	}
}

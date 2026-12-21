package semantic

import (
	"fmt"
	"sync/atomic"
	"testing"
)

func BenchmarkGenericInferenceCacheParallelHotKey(b *testing.B) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", primitive("number")); err != nil {
		b.Fatal(err)
	}
	cache := NewGenericInferenceCache(256)
	if _, err := constraints.SolveCached(cache); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := constraints.SolveCached(cache); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkGenericInferenceCacheParallelHotKeyLargeType measures the
// contention cost of cloning a substantial cached type graph on cache hits.
func BenchmarkGenericInferenceCacheParallelHotKeyLargeType(b *testing.B) {
	fields := make([]TypeField, 256)
	for index := range fields {
		fields[index] = TypeField{
			Name: fmt.Sprintf("column_%03d", index),
			Type: primitive("number"),
		}
	}
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBound("T", Type{Kind: TypeRecord, Fields: fields, Open: true}); err != nil {
		b.Fatal(err)
	}
	cache := NewGenericInferenceCache(256)
	if _, err := constraints.SolveCached(cache); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := constraints.SolveCached(cache); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkGenericInferenceCacheParallelDistinctKeys(b *testing.B) {
	cache := NewGenericInferenceCache(256)
	var sequence uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			key := fmt.Sprintf("benchmark-key-%d", atomic.AddUint64(&sequence, 1))
			_, err := cache.solveCoalesced(key, func() (map[string]Type, error) {
				return map[string]Type{"T": primitive("number")}, nil
			})
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinHistogramSingleFrequencyMerge compares the specialized
// low-cardinality path with the expanded-event reference implementation.
// Run with -benchmem on a functioning Go runner before drawing conclusions.
func BenchmarkJoinHistogramSingleFrequencyMerge(b *testing.B) {
	for _, size := range []int{256, 4096, 65536} {
		existing := make([]uint64, size)
		for i := range existing {
			existing[i] = uint64((size-i)/4 + 1)
		}
		removedFrequency := uint64(size/8 + 1)
		addedFrequency := removedFrequency + 1
		removed := map[uint64]uint64{removedFrequency: 2}
		added := map[uint64]uint64{addedFrequency: 2}

		b.Run(fmt.Sprintf("buckets-%d/specialized", size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size * 8))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result, err := mergeJoinFrequencyHistogramCounts(existing, removed, added)
				if err != nil { b.Fatal(err) }
				if len(result) != size { b.Fatalf("result length = %d, want %d", len(result), size) }
			}
		})
		b.Run(fmt.Sprintf("buckets-%d/expanded-reference", size), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(size * 8))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				removedEvents, err := expandJoinHistogramFrequencyCounts(removed)
				if err != nil { b.Fatal(err) }
				addedEvents, err := expandJoinHistogramFrequencyCounts(added)
				if err != nil { b.Fatal(err) }
				result := mergeJoinFrequencyHistogram(existing, removedEvents, addedEvents)
				if len(result) != size { b.Fatalf("result length = %d, want %d", len(result), size) }
			}
		})
	}
}

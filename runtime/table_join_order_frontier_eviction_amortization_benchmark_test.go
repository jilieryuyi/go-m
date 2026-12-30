package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinOrderFrontierEvictionAmortization includes strategy setup in
// every iteration and varies the number of reservation/removal operations.
// Unlike the operation-isolation suites, this measures the full cost that a
// production strategy decision must amortize.
func BenchmarkJoinOrderFrontierEvictionAmortization(b *testing.B) {
	for _, size := range []int{8, 16, 32, 64, 128, 256, 512} {
		states := joinOrderFrontierEvictionBenchmarkStates(size)
		template := joinOrderFrontierEvictionLinearItems(states)
		for _, removalPercent := range []int{1, 5, 10, 25, 50, 75} {
			count := size * removalPercent / 100
			if count == 0 {
				count = 1
			}
			removals := joinOrderFrontierEvictionBenchmarkRemovals(size, count)
			name := fmt.Sprintf("size-%d/ops-%d", size, count)

			b.Run("indexed-heap/"+name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
					for _, signature := range removals {
						if !heap.remove(signature) {
							b.Fatal("indexed heap removal signature not found")
						}
					}
				}
			})

			b.Run("linear-scan/"+name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					items := append([]joinOrderDPRankedState(nil), template...)
					for _, signature := range removals {
						var ok bool
						items, ok = joinOrderFrontierEvictionLinearRemove(items, signature)
						if !ok {
							b.Fatal("linear scan removal signature not found")
						}
					}
				}
			})
		}
	}
}

package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinOrderFrontierEvictionHeapMixedRemovalScaleMatrix measures
// complete heap churn at multiple frontier sizes and arbitrary-removal ratios.
// All signatures and candidate states are prepared before the timer starts.
func BenchmarkJoinOrderFrontierEvictionHeapMixedRemovalScaleMatrix(b *testing.B) {
	for _, size := range []int{512, 2048, 8192, 16384} {
		states := make(map[string]joinOrderDPState, size)
		for index := 0; index < size; index++ {
			signature := fmt.Sprintf("matrix-%05d", index)
			states[signature] = joinOrderDPState{
				work: uint64((index * 7919) % size),
				rows: uint64(index + 1),
				order: []int{index % 31, (index * 7) % 37},
				feedbackApplied: true,
			}
		}

		for _, removalPercent := range []int{25, 50, 75} {
			removalCount := size * removalPercent / 100
			removals := make([]string, removalCount)
			for index := range removals {
				removals[index] = fmt.Sprintf("matrix-%05d", index*size/removalCount)
			}

			name := fmt.Sprintf("frontier-%d/remove-%d-percent", size, removalPercent)
			b.Run(name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(size))
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
					for _, signature := range removals {
						if !heap.remove(signature) {
							b.Fatal("precomputed removal signature was not found")
						}
					}
					for len(heap.items) > 0 {
						if _, ok := heap.popWorst(); !ok {
							b.Fatal("heap unexpectedly empty during drain")
						}
					}
				}
			})
		}
	}
}

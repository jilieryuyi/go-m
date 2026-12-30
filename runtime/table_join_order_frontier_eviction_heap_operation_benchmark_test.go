package runtime

import (
	"fmt"
	"testing"
)

func joinOrderFrontierEvictionBenchmarkStates(size int) map[string]joinOrderDPState {
	states := make(map[string]joinOrderDPState, size)
	for index := 0; index < size; index++ {
		states[fmt.Sprintf("isolated-%05d", index)] = joinOrderDPState{
			work: uint64((index * 7919) % size),
			rows: uint64(index + 1),
			order: []int{index % 31, (index * 7) % 37},
			feedbackApplied: true,
		}
	}
	return states
}

func joinOrderFrontierEvictionBenchmarkRemovals(size, count int) []string {
	removals := make([]string, count)
	for index := range removals {
		removals[index] = fmt.Sprintf("isolated-%05d", index*size/count)
	}
	return removals
}

// BenchmarkJoinOrderFrontierEvictionHeapOperationCosts separates constructor,
// arbitrary-removal, and root-drain measurements. For mutation-only cases,
// heap reconstruction is outside the timed region; timer transitions are
// therefore part of the harness overhead and should be interpreted accordingly.
func BenchmarkJoinOrderFrontierEvictionHeapOperationCosts(b *testing.B) {
	for _, size := range []int{512, 2048, 8192, 16384} {
		states := joinOrderFrontierEvictionBenchmarkStates(size)
		removals := joinOrderFrontierEvictionBenchmarkRemovals(size, size/2)

		b.Run(fmt.Sprintf("build/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				if len(heap.items) != size {
					b.Fatalf("heap size=%d, want %d", len(heap.items), size)
				}
			}
		})

		b.Run(fmt.Sprintf("remove-half/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				b.StartTimer()
				for _, signature := range removals {
					if !heap.remove(signature) {
						b.Fatal("precomputed removal signature was not found")
					}
				}
			}
		})

		b.Run(fmt.Sprintf("drain/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				b.StartTimer()
				for len(heap.items) > 0 {
					if _, ok := heap.popWorst(); !ok {
						b.Fatal("heap unexpectedly empty during drain")
					}
				}
			}
		})
	}
}

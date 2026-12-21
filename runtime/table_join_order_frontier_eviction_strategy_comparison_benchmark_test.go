package runtime

import (
	"fmt"
	"testing"
)

func joinOrderFrontierEvictionLinearItems(states map[string]joinOrderDPState) []joinOrderDPRankedState {
	items := make([]joinOrderDPRankedState, 0, len(states))
	for signature, state := range states {
		items = append(items, joinOrderDPRankedState{state: state, signature: signature})
	}
	return items
}

func joinOrderFrontierEvictionLinearRemove(items []joinOrderDPRankedState, signature string) ([]joinOrderDPRankedState, bool) {
	for index := range items {
		if items[index].signature != signature {
			continue
		}
		last := len(items) - 1
		items[index] = items[last]
		items[last] = joinOrderDPRankedState{}
		return items[:last], true
	}
	return items, false
}

func joinOrderFrontierEvictionLinearPopWorst(items []joinOrderDPRankedState) ([]joinOrderDPRankedState, bool) {
	if len(items) == 0 {
		return items, false
	}
	worst := 0
	for index := 1; index < len(items); index++ {
		left, right := items[index], items[worst]
		order := compareJoinOrderDPStateRank(right.state, left.state, nil)
		if order < 0 || (order == 0 && right.signature < left.signature) {
			worst = index
		}
	}
	last := len(items) - 1
	items[worst] = items[last]
	items[last] = joinOrderDPRankedState{}
	return items[:last], true
}

// BenchmarkJoinOrderFrontierEvictionStrategyComparison compares indexed
// arbitrary removal and heap root-drain against simple linear-scan references.
// Setup is excluded from mutation timings; only the operation sequence is timed.
func BenchmarkJoinOrderFrontierEvictionStrategyComparison(b *testing.B) {
	for _, size := range []int{16, 32, 64, 128, 512, 2048} {
		states := joinOrderFrontierEvictionBenchmarkStates(size)
		removals := joinOrderFrontierEvictionBenchmarkRemovals(size, size/2)
		linearTemplate := joinOrderFrontierEvictionLinearItems(states)

		b.Run(fmt.Sprintf("remove/indexed-heap/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				b.StartTimer()
				for _, signature := range removals {
					if !heap.remove(signature) {
						b.Fatal("indexed heap removal signature not found")
					}
				}
			}
		})

		b.Run(fmt.Sprintf("remove/linear-scan/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				items := append([]joinOrderDPRankedState(nil), linearTemplate...)
				b.StartTimer()
				for _, signature := range removals {
					var ok bool
					items, ok = joinOrderFrontierEvictionLinearRemove(items, signature)
					if !ok {
						b.Fatal("linear scan removal signature not found")
					}
				}
			}
		})

		if size > 512 {
			continue
		}
		b.Run(fmt.Sprintf("drain/indexed-heap/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				b.StartTimer()
				for len(heap.items) > 0 {
					if _, ok := heap.popWorst(); !ok {
						b.Fatal("indexed heap unexpectedly empty")
					}
				}
			}
		})

		b.Run(fmt.Sprintf("drain/linear-scan/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for iteration := 0; iteration < b.N; iteration++ {
				b.StopTimer()
				items := append([]joinOrderDPRankedState(nil), linearTemplate...)
				b.StartTimer()
				for len(items) > 0 {
					var ok bool
					items, ok = joinOrderFrontierEvictionLinearPopWorst(items)
					if !ok {
						b.Fatal("linear scan unexpectedly empty")
					}
				}
			}
		})
	}
}

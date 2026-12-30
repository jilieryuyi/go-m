package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinOrderFrontierEvictionHeapMixedRemovalChurnPrecomputedSignatures
// excludes signature formatting from the timed region so the result isolates
// heap construction, indexed arbitrary removal, and root-drain costs.
func BenchmarkJoinOrderFrontierEvictionHeapMixedRemovalChurnPrecomputedSignatures(b *testing.B) {
	const size = 2048
	states := make(map[string]joinOrderDPState, size)
	removals := make([]string, size/2)
	for index := 0; index < size; index++ {
		signature := fmt.Sprintf("churn-%05d", index)
		states[signature] = joinOrderDPState{
			work: uint64((index * 7919) % size),
			rows: uint64(index + 1),
			order: []int{index % 31, (index * 7) % 37},
			distinct: map[string]uint64{"k": uint64(index + 1)},
			maxFrequency: map[string]uint64{"k": uint64(index%13 + 1)},
			valueFrequency: map[string]map[string]uint64{"k": {"v": uint64(index%17 + 1)}},
			feedbackApplied: true,
		}
		if index%2 == 0 {
			removals[index/2] = signature
		}
	}

	b.ReportAllocs()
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
}

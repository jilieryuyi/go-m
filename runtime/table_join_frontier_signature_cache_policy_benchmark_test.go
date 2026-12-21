package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinOrderFrontierSignatureCachePolicy compares the production
// bounded source-index cache with the sparse-signature path around the policy
// boundary. State construction is outside the timed region; ReportAllocs
// includes the per-retention cache allocation and signature encoding work.
func BenchmarkJoinOrderFrontierSignatureCachePolicy(b *testing.B) {
	const limit = 256
	for _, candidateCount := range []int{limit + 1, 2 * limit, 2*limit + 1, 1024, 4096} {
		for _, keyCount := range []int{0, 8, 64} {
			states := make([]joinOrderDPState, candidateCount)
			for index := range states {
				state := joinOrderDPState{
					rows: uint64(1000 + index),
					work: uint64(1 + (index*37)%997),
					order: []int{index % 31, (index*7 + 3) % 31},
				}
				if keyCount > 0 {
					state.distinct = make(map[string]uint64, keyCount)
					for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
						key := fmt.Sprintf("signature-cache-key-%03d", keyIndex)
						state.distinct[key] = uint64(1 + (index*19+keyIndex*11)%997)
					}
				}
				states[index] = state
			}
			for _, cache := range []bool{false, true} {
				name := "sparse"
				if cache {
					name = "bounded-cache"
				}
				b.Run(fmt.Sprintf("candidates_%05d/keys_%03d/%s", candidateCount, keyCount, name), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						source := joinOrderFrontierCandidateSource{
							states: states,
							workspace: new(joinOrderSignatureWorkspace),
						}
						if cache {
							source.prepareSignatureCache()
						}
						// Two passes model the repeated candidate visits made by
						// reservation after the initial Top-K scan. The cache is
						// prepared only in the bounded-cache arm.
						joinOrderFrontierReservationWinnerBenchmarkSink =
							retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, true, nil)
						joinOrderFrontierReservationWinnerBenchmarkSink =
							retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, true, nil)
					}
				})
			}
		}
	}
}

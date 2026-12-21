package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureSpreadBenchmarkSink map[string]joinOrderDPState

// BenchmarkJoinOrderReservationSignatureSpread measures the reservation
// collector with precomputed ranked signatures at controlled duplicate rates.
// Fixture construction and signature assignment are outside the timed loop;
// the benchmark therefore isolates retention/reservation work rather than
// canonical signature encoding.
func BenchmarkJoinOrderReservationSignatureSpread(b *testing.B) {
	for _, candidateCount := range []int{256, 1024, 4096} {
		for _, keyCount := range []int{32, 128} {
			states := joinOrderFrontierReservationPartialOverlapStates(candidateCount, keyCount)
			for _, spread := range []int{4, 16, 64, 256} {
				if spread > candidateCount {
					continue
				}
				ranked := make([]joinOrderDPRankedState, candidateCount)
				for index, state := range states {
					ranked[index] = joinOrderDPRankedState{
						signature: fmt.Sprintf("benchmark-signature-%04d", index%spread),
						state: state,
					}
				}
				source := joinOrderFrontierCandidateSource{ranked: ranked}
				b.Run(fmt.Sprintf("candidates_%05d/keys_%03d/signature_spread_%03d",
					candidateCount, keyCount, spread), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						joinOrderSignatureSpreadBenchmarkSink =
							retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
								source, 64, true, nil,
							)
					}
				})
			}
		}
	}
}

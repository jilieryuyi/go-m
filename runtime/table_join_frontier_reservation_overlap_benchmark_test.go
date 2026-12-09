package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkJoinOrderReservationWinnerOverlap measures how winner-index
// collection scales when many statistics keys resolve to the same few
// candidates versus a broad set of distinct candidates. Fixture construction
// is excluded from the timed region.
var joinOrderFrontierReservationWinnerBenchmarkSink map[string]joinOrderDPState

func BenchmarkJoinOrderReservationWinnerOverlap(b *testing.B) {
	const (
		candidateCount = 512
		frontierLimit  = 64
		keyCount       = 128
	)
	for _, winnerSpread := range []int{1, 2, 4, 16, 64, 128} {
		states := make([]joinOrderDPState, candidateCount)
		for candidateIndex := range states {
			state := joinOrderDPState{
				rows: uint64(1000 + candidateIndex*17),
				work: uint64(1 + (candidateIndex*7919)%100003),
				order: []int{candidateIndex % 31, (candidateIndex*7 + 3) % 31},
				distinct: make(map[string]uint64, keyCount),
				maxFrequency: make(map[string]uint64, keyCount),
			}
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("reservation-key-%03d", keyIndex)
				winner := keyIndex % winnerSpread
				ndv := uint64(10 + (candidateIndex*13+keyIndex*7)%97)
				if candidateIndex == winner {
					ndv = 1_000_000 + uint64(keyIndex)
				}
				state.distinct[key] = ndv
				state.maxFrequency[key] = uint64(1 + (candidateIndex*3+keyIndex)%11)
			}
			states[candidateIndex] = state
		}
		b.Run(fmt.Sprintf("winner_spread_%03d", winnerSpread), func(b *testing.B) {
			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				joinOrderFrontierReservationWinnerBenchmarkSink =
					retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						source, frontierLimit, true, nil,
					)
			}
		})
	}
}

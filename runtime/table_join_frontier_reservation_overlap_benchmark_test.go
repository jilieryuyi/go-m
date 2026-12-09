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
		for _, overlapMode := range []string{"aligned", "partial", "disjoint"} {
			states := make([]joinOrderDPState, candidateCount)
			for candidateIndex := range states {
				state := joinOrderDPState{
					rows:         uint64(1000 + candidateIndex*17),
					work:         uint64(1 + (candidateIndex*7919)%100003),
					order:        []int{candidateIndex % 31, (candidateIndex*7 + 3) % 31},
					distinct:     make(map[string]uint64, keyCount),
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

					skewWinner := winner
					switch overlapMode {
					case "partial":
						if keyIndex%2 != 0 {
							skewWinner = (winner + 1) % winnerSpread
						}
					case "disjoint":
						skewWinner = (winner + 1) % winnerSpread
					}
					frequency := uint64(1_000_000)
					if candidateIndex == skewWinner {
						frequency = 1
					}
					state.maxFrequency[key] = frequency
				}
				states[candidateIndex] = state
			}

			ranked := make([]joinOrderDPRankedState, len(states))
			for index, state := range states {
				ranked[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
			}
			for _, sourceKind := range []string{"state_backed", "ranked_precomputed", "ranked_signature_spread_004", "ranked_signature_spread_016", "ranked_signature_spread_064"} {
				b.Run(fmt.Sprintf("winner_spread_%03d/overlap_%s/%s", winnerSpread, overlapMode, sourceKind), func(b *testing.B) {
					source := joinOrderFrontierCandidateSource{workspace: new(joinOrderSignatureWorkspace)}
					if sourceKind == "state_backed" {
						source.states = states
					} else {
						source.ranked = ranked
						if sourceKind != "ranked_precomputed" {
							spread := 4
							if sourceKind == "ranked_signature_spread_016" {
								spread = 16
							} else if sourceKind == "ranked_signature_spread_064" {
								spread = 64
							}
							source.ranked = append([]joinOrderDPRankedState(nil), ranked...)
							for index := range source.ranked {
								source.ranked[index].signature = fmt.Sprintf("synthetic-signature-%03d", index%spread)
							}
						}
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
	}
}

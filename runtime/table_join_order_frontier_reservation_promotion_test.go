package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderReservationPromotionOverlapRetainsBoundaryWinners verifies the
// actual collector, not only the benchmark fixture's key-union arithmetic.
// The NDV-only prefix owns prefix-only keys; the first histogram candidate
// shares part of that domain and introduces histogram-only keys.
func TestJoinOrderReservationPromotionOverlapRetainsBoundaryWinners(t *testing.T) {
	const candidateCount = 8
	const keyCount = 6
	const histogramStart = 4
	const frontierLimit = 3

	for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
		t.Run(fmt.Sprintf("prefix_overlap_%d_percent", overlapPercent), func(t *testing.T) {
			sharedKeys := keyCount * overlapPercent / 100
			states := make([]joinOrderDPState, candidateCount)
			for index := range states {
				rows := uint64(2000 + index*100)
				if index == histogramStart-1 {
					// The last prefix candidate is also the minimum-row
					// reservation and the winner for prefix-only keys.
					rows = 1000
				}
				state := joinOrderDPState{
					rows: rows,
					work: uint64(index + 1),
					order: []int{index},
					confidenceLineage: 1,
					distinct: make(map[string]uint64, keyCount),
				}
				if index == histogramStart-1 {
					state.confidenceLineage = 0
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("prefix-key-%02d", keyIndex)
					if index >= histogramStart && keyIndex >= sharedKeys {
						key = fmt.Sprintf("histogram-key-%02d", keyIndex)
					}
					ndv := uint64(10 + index)
					if index == candidateCount-1 || (index == histogramStart-1 && keyIndex >= sharedKeys) {
						ndv = 1000
					}
					state.distinct[key] = ndv
				}
				if index >= histogramStart {
					state.maxFrequency = make(map[string]uint64, keyCount)
					for key := range state.distinct {
						frequency := uint64(100 + index)
						if index == histogramStart {
							frequency = 1
						}
						state.maxFrequency[key] = frequency
					}
				}
				states[index] = state
			}

			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				source, frontierLimit, false, nil,
			)
			for _, winnerIndex := range []int{histogramStart - 1, histogramStart, candidateCount - 1} {
				signature := joinOrderStateSignature(states[winnerIndex])
				if _, exists := kept[signature]; !exists {
					t.Fatalf("overlap %d%% lost required reservation winner candidate %d", overlapPercent, winnerIndex)
				}
			}
			if len(kept) != frontierLimit {
				t.Fatalf("overlap %d%% retained %d candidates, want frontier limit %d", overlapPercent, len(kept), frontierLimit)
			}
		})
	}
}

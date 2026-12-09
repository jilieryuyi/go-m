package runtime

import (
	"fmt"
	"testing"
)

var joinOrderFrontierReservationWinnerBenchmarkSink map[string]joinOrderDPState

func joinOrderFrontierReservationWinnerStates(count, keyCount int) []joinOrderDPState {
	states := make([]joinOrderDPState, count)
	for index := range states {
		rows := uint64(10000 + (index*7919)%100000)
		state := joinOrderDPState{
			rows: rows,
			work: uint64((index*104729)%1000003 + 1),
			order: []int{index % 31, (index * 7) % 31, (index * 13) % 31},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("join-key-%03d", keyIndex)
			state.distinct[key] = uint64(1 + (index*(keyIndex+3)+keyIndex*17)%4093)
			state.maxFrequency[key] = uint64(1 + (index*(keyIndex+11)+keyIndex*5)%int(rows))
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationWinnerMemo exercises the multi-pass
// cardinality reservation path directly. Each candidate carries many shared
// equality-key dimensions, causing winner comparisons and signature lookups
// to recur across both NDV and skew reservation passes.
func BenchmarkJoinOrderFrontierReservationWinnerMemo(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		for _, keyCount := range []int{1, 4, 32, 128} {
			states := joinOrderFrontierReservationWinnerStates(count, keyCount)
			for _, workspaceMode := range []string{"reused", "none"} {
				b.Run(fmt.Sprintf("states_%04d/keys_%03d/%s", count, keyCount, workspaceMode), func(b *testing.B) {
					source := joinOrderFrontierCandidateSource{states: states}
					if workspaceMode == "reused" {
						source.workspace = new(joinOrderSignatureWorkspace)
					}
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						joinOrderFrontierReservationWinnerBenchmarkSink =
							retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
								source, 64, true, nil,
							)
					}
				})
			}
		}
	}
}

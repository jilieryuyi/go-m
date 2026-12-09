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

// joinOrderFrontierReservationUniformWinnerStates creates a high-overlap
// workload: one candidate wins every NDV and skew key, so winner collection
// can avoid signature deduplication and sorting for both stages.
func joinOrderFrontierReservationUniformWinnerStates(count, keyCount int) []joinOrderDPState {
	states := joinOrderFrontierReservationWinnerStates(count, keyCount)
	if count == 0 {
		return states
	}
	winner := &states[count/2]
	winner.rows = ^uint64(0)
	for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
		key := fmt.Sprintf("join-key-%03d", keyIndex)
		winner.distinct[key] = 1 << 40
		winner.maxFrequency[key] = 1
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationWinnerMemo exercises the multi-pass
// cardinality reservation path directly. Each candidate carries many shared
// equality-key dimensions, causing winner comparisons and signature lookups
// to recur across both NDV and skew reservation passes.
func BenchmarkJoinOrderFrontierReservationWinnerMemo(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 8192} {
		for _, keyCount := range []int{1, 4, 32, 128, 256} {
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


// joinOrderFrontierReservationPartialOverlapStates makes many equality
// keys converge on three candidate indexes, exercising bounded signature
// deduplication without the all-keys-identical shortcut.
func joinOrderFrontierReservationPartialOverlapStates(count, keyCount int) []joinOrderDPState {
	states := make([]joinOrderDPState, count)
	for index := range states {
		state := joinOrderDPState{
			rows: ^uint64(0),
			work: uint64(1 + index%19),
			order: []int{index % 31, (index*7 + 1) % 31},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("join-key-%03d", keyIndex)
			state.distinct[key] = uint64(100 + index)
			state.maxFrequency[key] = ^uint64(0)
			if index == keyIndex%3 {
				state.distinct[key] = 1 << 40
				state.maxFrequency[key] = 1
			}
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationUniformWinners isolates the multi-key
// high-overlap case where all dimensions select one common candidate.
func BenchmarkJoinOrderFrontierReservationUniformWinners(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 8192} {
		for _, keyCount := range []int{4, 32, 128, 256} {
			states := joinOrderFrontierReservationUniformWinnerStates(count, keyCount)
			b.Run(fmt.Sprintf("states_%04d/keys_%03d", count, keyCount), func(b *testing.B) {
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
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


// joinOrderFrontierReservationDistinctWinnerStates assigns a separate
// source candidate to every equality key, forcing the winner collectors to
// promote their bounded index and Signature sets.
func joinOrderFrontierReservationDistinctWinnerStates(count, keyCount int) []joinOrderDPState {
	states := make([]joinOrderDPState, count)
	for index := range states {
		state := joinOrderDPState{
			rows: ^uint64(0),
			work: uint64(1 + index%23),
			order: []int{index % 31, (index*11 + 3) % 31},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("join-key-%03d", keyIndex)
			state.distinct[key] = uint64(100 + index)
			state.maxFrequency[key] = ^uint64(0)
			if index == keyIndex {
				state.distinct[key] = 1 << 40
				state.maxFrequency[key] = 1
			}
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationDistinctWinners measures the
// high-cardinality winner path at increasing candidate and key counts.
func BenchmarkJoinOrderFrontierReservationDistinctWinners(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 8192, 16384} {
		for _, keyCount := range []int{8, 32, 128, 256} {
			states := joinOrderFrontierReservationDistinctWinnerStates(count, keyCount)
			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			b.Run(fmt.Sprintf("states_%04d/keys_%03d", count, keyCount), func(b *testing.B) {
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

// BenchmarkJoinOrderFrontierReservationPartialOverlap measures the small
// distinct-winner path under 128-key overlap and increasing candidate counts.
func BenchmarkJoinOrderFrontierReservationPartialOverlap(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 8192, 16384} {
		for _, keyCount := range []int{8, 32, 128, 256} {
			states := joinOrderFrontierReservationPartialOverlapStates(count, keyCount)
			b.Run(fmt.Sprintf("states_%04d/keys_%03d", count, keyCount), func(b *testing.B) {
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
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

// BenchmarkJoinOrderFrontierReservationWithoutEqualityKeys measures the
// confidence/minimum-row reservation path when no equality-key statistics
// exist. It isolates the empty-key fast path from NDV/skew winner collection.
func BenchmarkJoinOrderFrontierReservationWithoutEqualityKeys(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 16384} {
		states := make([]joinOrderDPState, count)
		for index := range states {
			states[index] = joinOrderDPState{
				rows: uint64(1000 + (index*113)%7919),
				work: uint64(1 + (index*37)%997),
				order: []int{index % 23, (index*7 + 5) % 23},
				confidenceLineage: uint16((index * 13) % 32),
			}
		}
		source := joinOrderFrontierCandidateSource{
			states: states,
			workspace: new(joinOrderSignatureWorkspace),
		}
		b.Run(fmt.Sprintf("states_%05d", count), func(b *testing.B) {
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

// BenchmarkJoinOrderFrontierReservationNDVOnly isolates high-cardinality
// NDV winner collection when no frequency histograms are available.
func BenchmarkJoinOrderFrontierReservationNDVOnly(b *testing.B) {
	for _, count := range []int{256, 1024, 4096, 8192} {
		for _, keyCount := range []int{8, 32, 128, 256} {
			states := make([]joinOrderDPState, count)
			for index := range states {
				state := joinOrderDPState{
					rows: uint64(100 + (index*71)%8191),
					work: uint64(1 + (index*29)%997),
					order: []int{index % 29, (index*13 + 7) % 29},
					distinct: make(map[string]uint64, keyCount),
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("ndv-only-key-%03d", keyIndex)
					state.distinct[key] = uint64(100 + index + keyIndex%7)
					if index == (keyIndex*11)%count {
						state.distinct[key] = 1 << 40
					}
				}
				states[index] = state
			}
			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			b.Run(fmt.Sprintf("states_%04d/keys_%03d", count, keyCount), func(b *testing.B) {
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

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

// joinOrderFrontierReservationEvidenceModeStates builds identical NDV data
// for two evidence modes. Histogram mode adds maxFrequency entries for every
// key; NDV-only mode leaves that map nil and exercises compact winner values.
func joinOrderFrontierReservationEvidenceModeStates(count, keyCount int, histogram bool) []joinOrderDPState {
	states := make([]joinOrderDPState, count)
	keys := make([]string, keyCount)
	for keyIndex := range keys {
		keys[keyIndex] = fmt.Sprintf("evidence-key-%05d", keyIndex)
	}
	for index := range states {
		rows := uint64(1_000_000 + index*97)
		state := joinOrderDPState{
			rows: rows,
			work: uint64(1 + (index*37)%count),
			order: []int{index % 31, (index*7 + 3) % 31},
			confidenceLineage: uint16(index % 16),
			distinct: make(map[string]uint64, keyCount),
			feedbackApplied: index%13 != 0,
		}
		if histogram && keyCount > 0 {
			state.maxFrequency = make(map[string]uint64, keyCount)
		}
		for keyIndex, key := range keys {
			ndv := uint64(10 + (index*29+keyIndex*17)%count)
			if index == (keyIndex*31+keyIndex/7)%count {
				ndv = rows
			}
			state.distinct[key] = ndv
			if histogram {
				frequency := uint64(1 + (index*19+keyIndex*11)%997)
				if index == (keyIndex*31+keyIndex/7)%count {
					frequency = 1
				}
				state.maxFrequency[key] = frequency
			}
		}
		states[index] = state
	}
	states[0].feedbackApplied = false
	return states
}

// BenchmarkJoinOrderFrontierReservationEvidenceMode compares the compact
// NDV-only winner map with the full NDV/Skew winner map on the same candidate
// and key dimensions. Run with -benchmem to capture B/op and allocs/op;
// no benchmark measurements are checked into source control.
func BenchmarkJoinOrderFrontierReservationEvidenceMode(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		for _, keyCount := range []int{32, 128, 512} {
			for _, evidenceMode := range []struct {
				name string
				histogram bool
			}{
				{name: "ndv-only"},
				{name: "histogram", histogram: true},
			} {
				states := joinOrderFrontierReservationEvidenceModeStates(count, keyCount, evidenceMode.histogram)
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
				}
				name := fmt.Sprintf("states_%04d/keys_%04d/%s", count, keyCount, evidenceMode.name)
				b.Run(name, func(b *testing.B) {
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


func joinOrderFrontierReservationMixedEvidenceStates(count, keyCount, histogramStart int) []joinOrderDPState {
	states := joinOrderFrontierReservationEvidenceModeStates(count, keyCount, false)
	if histogramStart < 0 {
		histogramStart = 0
	}
	if histogramStart > count {
		histogramStart = count
	}
	for index := histogramStart; index < count; index++ {
		state := &states[index]
		state.maxFrequency = make(map[string]uint64, keyCount)
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("evidence-key-%05d", keyIndex)
			state.maxFrequency[key] = uint64(1 + (index*19+keyIndex*11)%997)
		}
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationMixedEvidence measures the one-time
// compact-NDV to full-winner promotion at several evidence arrival points.
// The source contains identical NDV statistics; only the suffix beginning at
// histogramStart gains frequency observations.
func BenchmarkJoinOrderFrontierReservationMixedEvidence(b *testing.B) {
	for _, count := range []int{1024, 4096, 8192, 16384} {
		for _, keyCount := range []int{32, 128, 256} {
			for _, histogramPercent := range []int{25, 50, 75} {
				histogramStart := count * histogramPercent / 100
				states := joinOrderFrontierReservationMixedEvidenceStates(count, keyCount, histogramStart)
				b.Run(fmt.Sprintf("states_%05d/keys_%03d/histogram_after_%02d_percent", count, keyCount, histogramPercent), func(b *testing.B) {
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
}


// joinOrderFrontierReservationDisjointKeyStates gives each candidate its own
// equality-key namespace. Unlike the shared-key fixtures, the winner map's
// union cardinality grows with candidate count instead of remaining equal to
// the first candidate's key count.
func joinOrderFrontierReservationDisjointKeyStates(count, keysPerCandidate int) []joinOrderDPState {
	states := make([]joinOrderDPState, count)
	for index := range states {
		rows := uint64(1000 + index)
		state := joinOrderDPState{
			rows: rows,
			work: uint64(index + 1),
			order: []int{index},
			distinct: make(map[string]uint64, keysPerCandidate),
		}
		for keyIndex := 0; keyIndex < keysPerCandidate; keyIndex++ {
			key := fmt.Sprintf("candidate-%05d-key-%03d", index, keyIndex)
			state.distinct[key] = rows
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationDisjointKeyGrowth exposes winner-map
// growth when equality-key namespaces do not overlap between candidates.
// It complements shared-key benchmarks where len(first.distinct) is a good
// approximation of the final per-key winner map size.
func BenchmarkJoinOrderFrontierReservationDisjointKeyGrowth(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		for _, keysPerCandidate := range []int{1, 4, 16} {
			states := joinOrderFrontierReservationDisjointKeyStates(count, keysPerCandidate)
			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			b.Run(fmt.Sprintf("states_%05d/keys_per_candidate_%02d", count, keysPerCandidate), func(b *testing.B) {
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


// joinOrderFrontierReservationOverlapRatioStates creates a controlled key
// overlap ratio. sharedKeys are present in every candidate; remaining keys
// are candidate-local, making the union size deterministic.
func joinOrderFrontierReservationOverlapRatioStates(count, keysPerCandidate, overlapPercent int) []joinOrderDPState {
	if overlapPercent < 0 {
		overlapPercent = 0
	}
	if overlapPercent > 100 {
		overlapPercent = 100
	}
	sharedKeys := keysPerCandidate * overlapPercent / 100
	states := make([]joinOrderDPState, count)
	for index := range states {
		rows := uint64(1000 + index)
		state := joinOrderDPState{
			rows: rows,
			work: uint64(index + 1),
			order: []int{index},
			distinct: make(map[string]uint64, keysPerCandidate),
		}
		for keyIndex := 0; keyIndex < sharedKeys; keyIndex++ {
			key := fmt.Sprintf("shared-overlap-key-%03d", keyIndex)
			state.distinct[key] = rows
		}
		for keyIndex := sharedKeys; keyIndex < keysPerCandidate; keyIndex++ {
			key := fmt.Sprintf("candidate-%05d-overlap-key-%03d", index, keyIndex)
			state.distinct[key] = rows
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationKeyOverlapSweep compares disjoint,
// partially shared, and fully shared key namespaces. The overlap percentage
// applies to each candidate's key set; the remainder is candidate-local.
func BenchmarkJoinOrderFrontierReservationKeyOverlapSweep(b *testing.B) {
	for _, count := range []int{1024, 4096} {
		for _, keysPerCandidate := range []int{4, 16} {
			for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
				states := joinOrderFrontierReservationOverlapRatioStates(count, keysPerCandidate, overlapPercent)
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
				}
				b.Run(fmt.Sprintf("states_%05d/keys_%02d/overlap_%03d", count, keysPerCandidate, overlapPercent), func(b *testing.B) {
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


var joinOrderFrontierReservationCapacityBenchmarkSink map[string]struct{}

// BenchmarkJoinOrderFrontierReservationCapacityStrategies isolates the
// allocation trade-off behind winner-map sizing. The exact-union variants
// include the cost of scanning candidate key maps; the oracle variant uses
// the fixture's known union cardinality and is only a lower-bound reference.
func BenchmarkJoinOrderFrontierReservationCapacityStrategies(b *testing.B) {
	for _, count := range []int{1024, 4096} {
		for _, keysPerCandidate := range []int{4, 16} {
			for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
				states := joinOrderFrontierReservationOverlapRatioStates(count, keysPerCandidate, overlapPercent)
				sharedKeys := keysPerCandidate * overlapPercent / 100
				exactUnion := sharedKeys + count*(keysPerCandidate-sharedKeys)
				upperBound := count * keysPerCandidate
				name := fmt.Sprintf("states_%05d/keys_%02d/overlap_%03d", count, keysPerCandidate, overlapPercent)
				b.Run(name+"/first_candidate_capacity", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						seen := make(map[string]struct{}, keysPerCandidate)
						for _, state := range states {
							for key := range state.distinct {
								seen[key] = struct{}{}
							}
						}
						joinOrderFrontierReservationCapacityBenchmarkSink = seen
					}
				})
				b.Run(name+"/summed_upper_bound_capacity", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						seen := make(map[string]struct{}, upperBound)
						for _, state := range states {
							for key := range state.distinct {
								seen[key] = struct{}{}
							}
						}
						joinOrderFrontierReservationCapacityBenchmarkSink = seen
					}
				})
				b.Run(name+"/exact_union_oracle_capacity", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						seen := make(map[string]struct{}, exactUnion)
						for _, state := range states {
							for key := range state.distinct {
								seen[key] = struct{}{}
							}
						}
						joinOrderFrontierReservationCapacityBenchmarkSink = seen
					}
				})
				b.Run(name+"/count_union_then_allocate", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						counted := make(map[string]struct{}, keysPerCandidate)
						for _, state := range states {
							for key := range state.distinct {
								counted[key] = struct{}{}
							}
						}
						seen := make(map[string]struct{}, len(counted))
						for key := range states[0].distinct {
							seen[key] = struct{}{}
						}
						for _, state := range states[1:] {
							for key := range state.distinct {
								seen[key] = struct{}{}
							}
						}
						joinOrderFrontierReservationCapacityBenchmarkSink = seen
					}
				})
			}
		}
	}
}


// joinOrderFrontierReservationPromotionOverlapStates models the precise
// boundary that sizes the NDV-to-histogram promotion map: an NDV-only prefix
// owns prefix keys, while the first histogram candidate overlaps a controlled
// fraction of those keys and introduces the remainder as new keys.
func joinOrderFrontierReservationPromotionOverlapStates(count, keyCount, histogramStart, overlapPercent int) []joinOrderDPState {
	if overlapPercent < 0 {
		overlapPercent = 0
	}
	if overlapPercent > 100 {
		overlapPercent = 100
	}
	if histogramStart < 0 {
		histogramStart = 0
	}
	if histogramStart > count {
		histogramStart = count
	}
	sharedKeys := keyCount * overlapPercent / 100
	states := make([]joinOrderDPState, count)
	for index := range states {
		rows := uint64(1_000_000 + index*97)
		state := joinOrderDPState{
			rows: rows,
			work: uint64(index + 1),
			order: []int{index},
			distinct: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := ""
			if index < histogramStart || keyIndex < sharedKeys {
				key = fmt.Sprintf("promotion-prefix-key-%03d", keyIndex)
			} else {
				key = fmt.Sprintf("promotion-histogram-key-%03d", keyIndex)
			}
			state.distinct[key] = rows
		}
		if index >= histogramStart {
			state.maxFrequency = make(map[string]uint64, keyCount)
			for key := range state.distinct {
				state.maxFrequency[key] = uint64(1 + (index*19+len(key))%997)
			}
		}
		states[index] = state
	}
	return states
}

// BenchmarkJoinOrderFrontierReservationPromotionOverlap varies overlap
// specifically between the NDV-only prefix and the first histogram-bearing
// candidate. This targets the initial capacity expression used at promotion,
// unlike an all-candidate overlap sweep.
func BenchmarkJoinOrderFrontierReservationPromotionOverlap(b *testing.B) {
	for _, count := range []int{1024, 4096} {
		for _, keyCount := range []int{16, 64, 256} {
			for _, histogramPercent := range []int{25, 50, 75} {
				histogramStart := count * histogramPercent / 100
				for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
					states := joinOrderFrontierReservationPromotionOverlapStates(count, keyCount, histogramStart, overlapPercent)
					source := joinOrderFrontierCandidateSource{
						states: states,
						workspace: new(joinOrderSignatureWorkspace),
					}
					name := fmt.Sprintf("states_%05d/keys_%03d/histogram_after_%02d_percent/prefix_overlap_%03d", count, keyCount, histogramPercent, overlapPercent)
					b.Run(name, func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for iteration := 0; iteration < b.N; iteration++ {
							joinOrderFrontierReservationWinnerBenchmarkSink =
								retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, 64, true, nil)
						}
					})
				}
			}
		}
	}
}

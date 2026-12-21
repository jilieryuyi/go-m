package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

var joinOrderReservationMixedEvidenceBenchmarkSink map[string]joinOrderDPState

func joinOrderReservationMixedEvidenceStates(candidateCount, keyCount, histogramStart, overlapPercent int) []joinOrderDPState {
	states := make([]joinOrderDPState, candidateCount)
	sharedKeys := keyCount * overlapPercent / 100
	for candidateIndex := range states {
		state := joinOrderDPState{
			rows: uint64(100000 + candidateIndex),
			work: uint64((candidateIndex*104729)%1000003 + 1),
			order: []int{candidateIndex % 31, (candidateIndex * 7) % 31},
			confidenceLineage: uint16(candidateIndex % 7),
			feedbackApplied: candidateIndex != 0,
			distinct: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("prefix-key-%04d", keyIndex)
			if candidateIndex >= histogramStart && keyIndex >= sharedKeys {
				key = fmt.Sprintf("histogram-key-%04d", keyIndex)
			}
			state.distinct[key] = uint64(10 + candidateIndex + keyIndex)
		}
		if candidateIndex >= histogramStart {
			state.maxFrequency = make(map[string]uint64, keyCount)
			for key := range state.distinct {
				state.maxFrequency[key] = uint64(1 + candidateIndex%7)
			}
		}
		states[candidateIndex] = state
	}
	return states
}

func TestJoinOrderReservationMixedEvidenceFixtureBoundary(t *testing.T) {
	for _, candidateCount := range []int{16, 64} {
		for _, keyCount := range []int{4, 16} {
			for _, histogramPercent := range []int{25, 50, 75} {
				for _, overlapPercent := range []int{0, 50, 100} {
					histogramStart := candidateCount * (100 - histogramPercent) / 100
					states := joinOrderReservationMixedEvidenceStates(candidateCount, keyCount, histogramStart, overlapPercent)
					for index, state := range states {
						hasHistogram := len(state.maxFrequency) != 0
						if hasHistogram != (index >= histogramStart) {
							t.Fatalf("candidates=%d keys=%d histogram=%d%% overlap=%d%% index=%d: histogram=%t",
								candidateCount, keyCount, histogramPercent, overlapPercent, index, hasHistogram)
						}
					}
					sharedKeys := keyCount * overlapPercent / 100
					wantUnion := keyCount + keyCount - sharedKeys
					if overlapPercent == 100 {
						wantUnion = keyCount
					}
					firstHistogram := states[histogramStart]
					union := make(map[string]struct{}, len(states[histogramStart-1].distinct)+len(firstHistogram.distinct))
					for key := range states[histogramStart-1].distinct {
						union[key] = struct{}{}
					}
					for key := range firstHistogram.distinct {
						union[key] = struct{}{}
					}
					if len(union) != wantUnion {
						t.Fatalf("candidates=%d keys=%d histogram=%d%% overlap=%d%%: union=%d want=%d",
							candidateCount, keyCount, histogramPercent, overlapPercent, len(union), wantUnion)
					}
				}
			}
		}
	}
}

func TestJoinOrderReservationMixedEvidenceMatchesReference(t *testing.T) {
	for _, candidateCount := range []int{16, 32, 64} {
		for _, keyCount := range []int{4, 8} {
			for _, histogramPercent := range []int{25, 50, 75} {
				for _, overlapPercent := range []int{0, 50, 100} {
					histogramStart := candidateCount * (100 - histogramPercent) / 100
					states := joinOrderReservationMixedEvidenceStates(candidateCount, keyCount, histogramStart, overlapPercent)
					candidates := make([]joinOrderDPRankedState, len(states))
					for index, state := range states {
						candidates[index] = joinOrderDPRankedState{signature: joinOrderStateSignature(state), state: state}
					}
					for _, capacity := range []int{3, 8, 16} {
						for _, workspaceMode := range []string{"reused", "none"} {
							source := joinOrderFrontierCandidateSource{states: states}
							if workspaceMode == "reused" {
								source.workspace = new(joinOrderSignatureWorkspace)
							}
							got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
								source, capacity, true, nil,
							)
							want := referenceJoinOrderReservation(candidates, capacity, true, nil)
							if !reflect.DeepEqual(got, want) {
								t.Fatalf("candidates=%d keys=%d histogram=%d%% overlap=%d%% capacity=%d workspace=%s: production collector differs from reference",
									candidateCount, keyCount, histogramPercent, overlapPercent, capacity, workspaceMode)
							}
						}
					}
				}
			}
		}
	}
}

// BenchmarkJoinOrderReservationMixedEvidence measures the real reservation
// collector across the NDV-only to histogram-evidence boundary. It includes
// the first-pass frontier, compact NDV winner accumulation, promotion, later
// histogram updates, and final reservations. Fixture creation is untimed.
func BenchmarkJoinOrderReservationMixedEvidence(b *testing.B) {
	for _, candidateCount := range []int{256, 1024, 4096} {
		for _, keyCount := range []int{8, 32} {
			for _, histogramPercent := range []int{25, 75} {
				histogramStart := candidateCount * (100 - histogramPercent) / 100
				for _, overlapPercent := range []int{0, 50, 100} {
					states := joinOrderReservationMixedEvidenceStates(candidateCount, keyCount, histogramStart, overlapPercent)
					for _, workspaceMode := range []string{"reused", "none"} {
						name := fmt.Sprintf("candidates_%04d/keys_%03d/histogram_%02d%%/overlap_%03d%%/%s",
							candidateCount, keyCount, histogramPercent, overlapPercent, workspaceMode)
						b.Run(name, func(b *testing.B) {
							source := joinOrderFrontierCandidateSource{states: states}
							if workspaceMode == "reused" {
								source.workspace = new(joinOrderSignatureWorkspace)
							}
							b.ReportAllocs()
							b.ResetTimer()
							for iteration := 0; iteration < b.N; iteration++ {
								joinOrderReservationMixedEvidenceBenchmarkSink =
									retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
										source, 64, true, nil,
									)
							}
						})
					}
				}
			}
		}
	}
}

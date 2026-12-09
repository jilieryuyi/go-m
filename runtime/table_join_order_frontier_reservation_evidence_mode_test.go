package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestJoinOrderReservationEvidenceModeBenchmarkFixturesArePaired(t *testing.T) {
	for _, dimensions := range []struct {
		candidates int
		keys       int
	}{
		{candidates: 256, keys: 32},
		{candidates: 1024, keys: 128},
	} {
		t.Run(fmt.Sprintf("candidates_%d_keys_%d", dimensions.candidates, dimensions.keys), func(t *testing.T) {
			ndvOnly := joinOrderFrontierReservationEvidenceModeStates(dimensions.candidates, dimensions.keys, false)
			withHistogram := joinOrderFrontierReservationEvidenceModeStates(dimensions.candidates, dimensions.keys, true)
			if len(ndvOnly) != dimensions.candidates || len(withHistogram) != dimensions.candidates {
				t.Fatalf("fixture candidate count mismatch: ndv-only=%d histogram=%d", len(ndvOnly), len(withHistogram))
			}

			for candidateIndex := range ndvOnly {
				got, want := ndvOnly[candidateIndex], withHistogram[candidateIndex]
				if got.rows != want.rows || got.work != want.work ||
					got.confidenceLineage != want.confidenceLineage ||
					got.feedbackApplied != want.feedbackApplied ||
					!reflect.DeepEqual(got.order, want.order) ||
					!reflect.DeepEqual(got.distinct, want.distinct) {
					t.Fatalf("candidate %d differs outside histogram evidence", candidateIndex)
				}
				if got.maxFrequency != nil {
					t.Fatalf("NDV-only candidate %d unexpectedly has histogram evidence", candidateIndex)
				}
				if len(want.maxFrequency) != dimensions.keys {
					t.Fatalf("histogram candidate %d has %d keys, want %d", candidateIndex, len(want.maxFrequency), dimensions.keys)
				}
			}

			for keyIndex := 0; keyIndex < dimensions.keys; keyIndex++ {
				key := fmt.Sprintf("evidence-key-%05d", keyIndex)
				winnerIndex := (keyIndex*31 + keyIndex/7) % dimensions.candidates
				winner := withHistogram[winnerIndex]
				if winner.distinct[key] != winner.rows {
					t.Fatalf("key %q designated winner %d has NDV %d, want rows %d", key, winnerIndex, winner.distinct[key], winner.rows)
				}
				if winner.maxFrequency[key] != 1 {
					t.Fatalf("key %q designated winner %d has max frequency %d, want 1", key, winnerIndex, winner.maxFrequency[key])
				}
				for candidateIndex := range withHistogram {
					if candidateIndex == winnerIndex {
						continue
					}
					if withHistogram[candidateIndex].distinct[key] >= withHistogram[candidateIndex].rows {
						t.Fatalf("key %q has unexpected additional high-NDV candidate %d", key, candidateIndex)
					}
				}
			}
		})
	}
}


func TestJoinOrderReservationEvidenceModeFixturesCoverBoundaryDimensions(t *testing.T) {
	for _, candidates := range []int{1, 2, 7, 31, 64} {
		for _, keys := range []int{0, 1, 17, 65} {
			t.Run(fmt.Sprintf("candidates_%d_keys_%d", candidates, keys), func(t *testing.T) {
				ndvOnly := joinOrderFrontierReservationEvidenceModeStates(candidates, keys, false)
				withHistogram := joinOrderFrontierReservationEvidenceModeStates(candidates, keys, true)

				for candidateIndex := range ndvOnly {
					got, want := ndvOnly[candidateIndex], withHistogram[candidateIndex]
					if got.rows != want.rows || got.work != want.work ||
						got.confidenceLineage != want.confidenceLineage ||
						got.feedbackApplied != want.feedbackApplied ||
						!reflect.DeepEqual(got.order, want.order) ||
						!reflect.DeepEqual(got.distinct, want.distinct) {
						t.Fatalf("candidate %d differs outside histogram evidence", candidateIndex)
					}
					if got.maxFrequency != nil {
						t.Fatalf("NDV-only candidate %d unexpectedly has histogram evidence", candidateIndex)
					}
					if keys == 0 && want.maxFrequency != nil {
						t.Fatalf("histogram candidate %d allocated an empty frequency map", candidateIndex)
					}
					if keys > 0 && len(want.maxFrequency) != keys {
						t.Fatalf("histogram candidate %d has %d frequency keys, want %d", candidateIndex, len(want.maxFrequency), keys)
					}
				}

				for keyIndex := 0; keyIndex < keys; keyIndex++ {
					key := fmt.Sprintf("evidence-key-%05d", keyIndex)
					winnerIndex := (keyIndex*31 + keyIndex/7) % candidates
					winner := withHistogram[winnerIndex]
					if winner.distinct[key] != winner.rows || winner.maxFrequency[key] != 1 {
						t.Fatalf("key %q designated winner %d has inconsistent NDV/skew evidence", key, winnerIndex)
					}
					for candidateIndex, candidate := range withHistogram {
						if candidateIndex == winnerIndex {
							continue
						}
						if candidate.distinct[key] >= candidate.rows {
							t.Fatalf("key %q has a second high-NDV candidate %d", key, candidateIndex)
						}
					}
				}
			})
		}
	}
}


func TestJoinOrderReservationMixedEvidencePromotionPreservesWinners(t *testing.T) {
	for _, histogramIndex := range []int{0, 7} {
		t.Run(fmt.Sprintf("histogram_candidate_%d", histogramIndex), func(t *testing.T) {
			const candidateCount = 8
			const key = "mixed-evidence-key"
			states := make([]joinOrderDPState, candidateCount)
			for index := range states {
				state := joinOrderDPState{
					rows: uint64(1000 + index*100),
					work: uint64(index + 1),
					order: []int{index},
					distinct: map[string]uint64{key: uint64(10 + index)},
					confidenceLineage: 0,
				}
				if index == 3 {
					state.distinct[key] = 500
				}
				if index == histogramIndex {
					state.maxFrequency = map[string]uint64{key: 1}
				}
				states[index] = state
			}

			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, 3, false, nil)

			ndvWinnerSignature := joinOrderStateSignature(states[3])
			if _, exists := kept[ndvWinnerSignature]; !exists {
				t.Fatalf("NDV winner was lost when histogram evidence appeared at candidate %d", histogramIndex)
			}
			histogramWinnerSignature := joinOrderStateSignature(states[histogramIndex])
			if _, exists := kept[histogramWinnerSignature]; !exists {
				t.Fatalf("histogram/skew winner %d was not reserved", histogramIndex)
			}
		})
	}
}


func TestJoinOrderReservationMixedEvidencePromotionPreservesPerKeyWinners(t *testing.T) {
	const candidateCount = 8
	const keyA = "mixed-evidence-key-a"
	const keyB = "mixed-evidence-key-b"
	states := make([]joinOrderDPState, candidateCount)
	for index := range states {
		state := joinOrderDPState{
			rows: uint64(1000 + index*100),
			work: uint64(index + 1),
			order: []int{index},
			distinct: map[string]uint64{
				keyA: uint64(10 + index),
				keyB: uint64(20 + index),
			},
		}
		if index == 3 {
			state.distinct[keyA] = 500
		}
		if index == 2 {
			state.distinct[keyB] = 600
		}
		if index == 7 {
			// Histogram evidence is intentionally partial: key A remains
			// NDV-only while key B gains a skew observation.
			state.maxFrequency = map[string]uint64{keyB: 1}
		}
		states[index] = state
	}

	source := joinOrderFrontierCandidateSource{
		states: states,
		workspace: new(joinOrderSignatureWorkspace),
	}
	kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, 4, false, nil)
	for _, index := range []int{2, 3, 7} {
		signature := joinOrderStateSignature(states[index])
		if _, exists := kept[signature]; !exists {
			t.Fatalf("mixed-evidence promotion lost per-key winner candidate %d", index)
		}
	}
}


func TestJoinOrderReservationMixedEvidenceWinnerSetIsPermutationStable(t *testing.T) {
	const candidateCount = 8
	const keyA = "permutation-key-a"
	const keyB = "permutation-key-b"
	states := make([]joinOrderDPState, candidateCount)
	for index := range states {
		state := joinOrderDPState{
			rows: uint64(1000 + index*100),
			work: uint64(100 + index*13),
			order: []int{index},
			distinct: map[string]uint64{
				keyA: uint64(10 + index),
				keyB: uint64(20 + index),
			},
		}
		if index == 3 {
			state.distinct[keyA] = 500
		}
		if index == 2 {
			state.distinct[keyB] = 600
		}
		if index == 7 {
			state.maxFrequency = map[string]uint64{keyB: 1}
		}
		states[index] = state
	}

	retainedSignatures := func(candidates []joinOrderDPState) map[string]struct{} {
		source := joinOrderFrontierCandidateSource{
			states: candidates,
			workspace: new(joinOrderSignatureWorkspace),
		}
		kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, 4, false, nil)
		signatures := make(map[string]struct{}, len(kept))
		for signature := range kept {
			signatures[signature] = struct{}{}
		}
		return signatures
	}

	want := retainedSignatures(states)
	reversed := make([]joinOrderDPState, len(states))
	for index := range states {
		reversed[len(states)-1-index] = states[index]
	}
	if got := retainedSignatures(reversed); !reflect.DeepEqual(got, want) {
		t.Fatalf("reversing mixed-evidence candidates changed retained signatures: got %v, want %v", got, want)
	}

	rotated := make([]joinOrderDPState, len(states))
	copy(rotated, states[3:])
	copy(rotated[len(states)-3:], states[:3])
	if got := retainedSignatures(rotated); !reflect.DeepEqual(got, want) {
		t.Fatalf("rotating mixed-evidence candidates changed retained signatures: got %v, want %v", got, want)
	}
}


func TestJoinOrderReservationMixedEvidenceBenchmarkFixturesPromoteAtRequestedBoundary(t *testing.T) {
	const candidates = 32
	const keys = 17
	for _, histogramPercent := range []int{25, 50, 75} {
		t.Run(fmt.Sprintf("histogram_after_%d_percent", histogramPercent), func(t *testing.T) {
			histogramStart := candidates * histogramPercent / 100
			states := joinOrderFrontierReservationMixedEvidenceStates(candidates, keys, histogramStart)
			for index, state := range states {
				if len(state.distinct) != keys {
					t.Fatalf("candidate %d has %d NDV keys, want %d", index, len(state.distinct), keys)
				}
				if index < histogramStart && state.maxFrequency != nil {
					t.Fatalf("candidate %d has histogram evidence before boundary %d", index, histogramStart)
				}
				if index >= histogramStart && len(state.maxFrequency) != keys {
					t.Fatalf("candidate %d has %d histogram keys after boundary, want %d", index, len(state.maxFrequency), keys)
				}
				baseline := joinOrderFrontierReservationEvidenceModeStates(candidates, keys, false)[index]
				if state.rows != baseline.rows || state.work != baseline.work ||
					!reflect.DeepEqual(state.order, baseline.order) ||
					!reflect.DeepEqual(state.distinct, baseline.distinct) {
					t.Fatalf("candidate %d changed outside histogram evidence", index)
				}
			}
		})
	}
}

package runtime

import (
	"fmt"
	"math/rand"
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
			baselineStates := joinOrderFrontierReservationEvidenceModeStates(candidates, keys, false)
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
				baseline := baselineStates[index]
				if state.rows != baseline.rows || state.work != baseline.work ||
					!reflect.DeepEqual(state.order, baseline.order) ||
					!reflect.DeepEqual(state.distinct, baseline.distinct) {
					t.Fatalf("candidate %d changed outside histogram evidence", index)
				}
			}
		})
	}
}


func TestJoinOrderReservationPartialHistogramWinnersArePermutationStable(t *testing.T) {
	const candidateCount = 20
	const keyCount = 4
	const frontierLimit = 12
	states := make([]joinOrderDPState, candidateCount)
	ndvWinners := make([]int, keyCount)
	skewWinners := make([]int, keyCount)
	for index := range states {
		rows := uint64(1000 + index*100)
		states[index] = joinOrderDPState{
			rows: rows,
			work: uint64(index + 1),
			order: []int{index},
			distinct: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("partial-histogram-key-%d", keyIndex)
			states[index].distinct[key] = uint64(10 + index)
		}
	}
	// Put all eight evidence winners outside the initial top-12 work frontier.
	// Each NDV winner is independent from its corresponding sparse histogram
	// winner, so retaining them requires both reservation dimensions.
	for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
		ndvIndex := 12 + keyIndex
		skewIndex := 16 + keyIndex
		ndvWinners[keyIndex], skewWinners[keyIndex] = ndvIndex, skewIndex
		key := fmt.Sprintf("partial-histogram-key-%d", keyIndex)
		states[ndvIndex].distinct[key] = 1 << 40
		states[skewIndex].maxFrequency = map[string]uint64{key: 1}
	}
	// The skew candidates have a deliberately large row count and a small
	// observed bucket. Keep the same row count across them so the winner is
	// selected by its own key's sparse observation, not by candidate order.
	for _, index := range skewWinners {
		states[index].rows = 1 << 40
	}

	retained := func(candidates []joinOrderDPState) map[string]struct{} {
		source := joinOrderFrontierCandidateSource{
			states: candidates,
			workspace: new(joinOrderSignatureWorkspace),
		}
		kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			source, frontierLimit, false, nil,
		)
		signatures := make(map[string]struct{}, len(kept))
		for signature := range kept {
			signatures[signature] = struct{}{}
		}
		return signatures
	}
	want := retained(states)
	for _, index := range append(append([]int(nil), ndvWinners...), skewWinners...) {
		signature := joinOrderStateSignature(states[index])
		if _, exists := want[signature]; !exists {
			t.Fatalf("partial histogram winner candidate %d was not retained", index)
		}
	}

	checkPermutation := func(name string, candidates []joinOrderDPState) {
		t.Helper()
		if got := retained(candidates); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s changed retained signatures: got %v, want %v", name, got, want)
		}
	}
	reversed := make([]joinOrderDPState, candidateCount)
	for index := range states {
		reversed[candidateCount-1-index] = states[index]
	}
	checkPermutation("reverse", reversed)
	rotated := append(append([]joinOrderDPState(nil), states[7:]...), states[:7]...)
	checkPermutation("rotate", rotated)

	random := rand.New(rand.NewSource(1668))
	for iteration := 0; iteration < 64; iteration++ {
		permuted := append([]joinOrderDPState(nil), states...)
		random.Shuffle(len(permuted), func(i, j int) {
			permuted[i], permuted[j] = permuted[j], permuted[i]
		})
		checkPermutation(fmt.Sprintf("shuffle_%02d", iteration), permuted)
	}
}


func TestJoinOrderReservationDisjointKeyFixtureExpandsAcrossCandidates(t *testing.T) {
	const candidates = 19
	const keysPerCandidate = 3
	states := joinOrderFrontierReservationDisjointKeyStates(candidates, keysPerCandidate)
	seen := make(map[string]struct{}, candidates*keysPerCandidate)
	for index, state := range states {
		if len(state.distinct) != keysPerCandidate {
			t.Fatalf("candidate %d has %d keys, want %d", index, len(state.distinct), keysPerCandidate)
		}
		for key, ndv := range state.distinct {
			if _, exists := seen[key]; exists {
				t.Fatalf("key %q unexpectedly overlaps candidate namespaces", key)
			}
			seen[key] = struct{}{}
			if ndv != state.rows {
				t.Fatalf("candidate %d key %q has NDV %d, want rows %d", index, key, ndv, state.rows)
			}
		}
	}
	if got, want := len(seen), candidates*keysPerCandidate; got != want {
		t.Fatalf("union key count = %d, want %d", got, want)
	}
}


func TestJoinOrderReservationKeyOverlapRatioFixtureHasExpectedUnion(t *testing.T) {
	const candidates = 37
	const keysPerCandidate = 8
	for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
		t.Run(fmt.Sprintf("overlap_%d_percent", overlapPercent), func(t *testing.T) {
			states := joinOrderFrontierReservationOverlapRatioStates(candidates, keysPerCandidate, overlapPercent)
			sharedKeys := keysPerCandidate * overlapPercent / 100
			wantUnion := sharedKeys + candidates*(keysPerCandidate-sharedKeys)
			union := make(map[string]struct{}, wantUnion)
			for candidateIndex, state := range states {
				if len(state.distinct) != keysPerCandidate {
					t.Fatalf("candidate %d has %d keys, want %d", candidateIndex, len(state.distinct), keysPerCandidate)
				}
				for key, ndv := range state.distinct {
					if ndv != state.rows {
						t.Fatalf("candidate %d key %q has NDV %d, want rows %d", candidateIndex, key, ndv, state.rows)
					}
					union[key] = struct{}{}
				}
			}
			if got := len(union); got != wantUnion {
				t.Fatalf("union key count = %d, want %d (overlap %d%%)", got, wantUnion, overlapPercent)
			}
		})
	}
}


func TestJoinOrderReservationCapacityFixtureMatchesAllOverlapExtremes(t *testing.T) {
	const candidates = 23
	const keysPerCandidate = 12
	for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
		states := joinOrderFrontierReservationOverlapRatioStates(candidates, keysPerCandidate, overlapPercent)
		sharedKeys := keysPerCandidate * overlapPercent / 100
		wantUnion := sharedKeys + candidates*(keysPerCandidate-sharedKeys)
		seen := make(map[string]struct{}, wantUnion)
		for _, state := range states {
			for key := range state.distinct {
				seen[key] = struct{}{}
			}
		}
		if len(seen) != wantUnion {
			t.Fatalf("overlap %d%% produced union %d, want %d", overlapPercent, len(seen), wantUnion)
		}
	}
}


func TestJoinOrderReservationPromotionOverlapFixtureMatchesPrefixUnion(t *testing.T) {
	const candidates = 31
	const keyCount = 12
	const histogramStart = 11
	for _, overlapPercent := range []int{0, 25, 50, 75, 100} {
		states := joinOrderFrontierReservationPromotionOverlapStates(candidates, keyCount, histogramStart, overlapPercent)
		sharedKeys := keyCount * overlapPercent / 100
		wantUnion := keyCount + keyCount - sharedKeys
		seen := make(map[string]struct{}, wantUnion)
		for index, state := range states {
			if len(state.distinct) != keyCount {
				t.Fatalf("overlap %d%% candidate %d has %d distinct keys, want %d", overlapPercent, index, len(state.distinct), keyCount)
			}
			if index < histogramStart && len(state.maxFrequency) != 0 {
				t.Fatalf("overlap %d%% NDV-only candidate %d unexpectedly has histogram evidence", overlapPercent, index)
			}
			if index >= histogramStart && len(state.maxFrequency) != keyCount {
				t.Fatalf("overlap %d%% histogram candidate %d has %d frequency keys, want %d", overlapPercent, index, len(state.maxFrequency), keyCount)
			}
			for key := range state.distinct {
				seen[key] = struct{}{}
				if index >= histogramStart {
					if _, exists := state.maxFrequency[key]; !exists {
						t.Fatalf("overlap %d%% histogram candidate %d lacks frequency for key %q", overlapPercent, index, key)
					}
				}
			}
		}
		if len(seen) != wantUnion {
			t.Fatalf("overlap %d%% produced prefix/promotion union %d, want %d", overlapPercent, len(seen), wantUnion)
		}
	}
}

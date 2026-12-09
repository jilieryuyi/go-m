package runtime

import (
	"fmt"
	"math/bits"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// referenceJoinOrderReservation deliberately favors clarity over speed. It
// mirrors the reservation contract with full candidate scans and a linear
// eviction search; it does not use source-index winner tables or the
// production eviction heap.
func referenceJoinOrderReservation(
	candidates []joinOrderDPRankedState,
	limit int,
	reserveBaseline bool,
	stableRank []int,
) map[string]joinOrderDPState {
	kept := retainJoinOrderDPFrontierGeneratedWithStableRank(
		joinOrderFrontierCandidateSource{ranked: candidates}, limit, reserveBaseline, stableRank,
	)
	if limit <= 1 || len(candidates) <= limit || len(kept) == 0 {
		return kept
	}

	less := func(a, b joinOrderDPRankedState) bool {
		if a.state.work != b.state.work {
			return a.state.work < b.state.work
		}
		order := compareJoinOrderRelationOrder(a.state.order, b.state.order)
		if len(stableRank) != 0 {
			order = compareJoinOrderByStableRank(a.state.order, b.state.order, stableRank)
		}
		if order != 0 {
			return order < 0
		}
		return a.signature < b.signature
	}

	protected := make(map[string]bool)
	reserve := func(candidate joinOrderDPRankedState) {
		if _, exists := kept[candidate.signature]; exists {
			protected[candidate.signature] = true
			return
		}
		worstSignature := ""
		var worst joinOrderDPRankedState
		found := false
		for signature, state := range kept {
			if protected[signature] || (reserveBaseline && !state.feedbackApplied) {
				continue
			}
			item := joinOrderDPRankedState{signature: signature, state: state}
			if !found || less(worst, item) {
				worstSignature, worst, found = signature, item, true
			}
		}
		if !found {
			return
		}
		delete(kept, worstSignature)
		candidate.state.heuristic = true
		kept[candidate.signature] = candidate.state
		protected[candidate.signature] = true
	}

	bestBy := func(key string, skew bool) int {
		best := -1
		for i := range candidates {
			state := candidates[i].state
			ndv, hasNDV := state.distinct[key]
			if !hasNDV {
				continue
			}
			if skew {
				frequency := state.maxFrequency[key]
				if frequency == 0 || ndv == 0 || state.rows == 0 {
					continue
				}
			}
			if best < 0 {
				best = i
				continue
			}
			current := candidates[best].state
			currentNDV := current.distinct[key]
			better := false
			if skew {
				better = compareJoinOrderSkewRatio(
					state.maxFrequency[key], ndv, state.rows,
					current.maxFrequency[key], currentNDV, current.rows,
				) < 0
			} else {
				better = ndv > currentNDV
			}
			if better || ((!better) && ((!skew && ndv == currentNDV) ||
				(skew && compareJoinOrderSkewRatio(
					state.maxFrequency[key], ndv, state.rows,
					current.maxFrequency[key], currentNDV, current.rows,
				) == 0)) && less(candidates[i], candidates[best])) {
				best = i
			}
		}
		return best
	}

	strongest, smallest := -1, -1
	for i := range candidates {
		if strongest < 0 ||
			bits.OnesCount16(candidates[i].state.confidenceLineage) < bits.OnesCount16(candidates[strongest].state.confidenceLineage) ||
			(bits.OnesCount16(candidates[i].state.confidenceLineage) == bits.OnesCount16(candidates[strongest].state.confidenceLineage) &&
				less(candidates[i], candidates[strongest])) {
			strongest = i
		}
		if smallest < 0 || candidates[i].state.rows < candidates[smallest].state.rows ||
			(candidates[i].state.rows == candidates[smallest].state.rows && less(candidates[i], candidates[smallest])) {
			smallest = i
		}
	}
	if strongest >= 0 {
		reserve(candidates[strongest])
	}
	if smallest >= 0 {
		reserve(candidates[smallest])
	}

	keySet := make(map[string]struct{})
	for _, candidate := range candidates {
		for key := range candidate.state.distinct {
			keySet[key] = struct{}{}
		}
	}
	keys := make([]string, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	reserveWinners := func(skew bool) {
		bySignature := make(map[string]joinOrderDPRankedState)
		for _, key := range keys {
			index := bestBy(key, skew)
			if index >= 0 {
				// The production contract deduplicates signatures after
				// visiting per-key winners. Assignment intentionally keeps
				// the last winner for a duplicate signature.
				bySignature[candidates[index].signature] = candidates[index]
			}
		}
		ordered := make([]joinOrderDPRankedState, 0, len(bySignature))
		for _, candidate := range bySignature {
			ordered = append(ordered, candidate)
		}
		sort.Slice(ordered, func(i, j int) bool { return less(ordered[i], ordered[j]) })
		for _, candidate := range ordered {
			reserve(candidate)
		}
	}
	reserveWinners(false)
	reserveWinners(true)
	return kept
}

func TestJoinOrderCardinalityReservationMatchesIndependentReference(t *testing.T) {
	for scenario := 0; scenario < 64; scenario++ {
		candidateCount := 42 + scenario%7
		candidates := make([]joinOrderDPRankedState, candidateCount)
		for i := range candidates {
			rows := uint64(200 + (scenario*37+i*113)%5000)
			state := joinOrderDPState{
				work: uint64(1 + (scenario*101+i*47)%9000),
				rows: rows,
				order: []int{i % 9, (i*3 + scenario) % 9},
				confidenceLineage: uint16((i*7 + scenario*3) % 32),
				distinct: make(map[string]uint64),
				maxFrequency: make(map[string]uint64),
				feedbackApplied: i != 0,
			}
			for keyIndex := 0; keyIndex < 1+((i+scenario)%4); keyIndex++ {
				key := fmt.Sprintf("key-%d", (keyIndex+i/3+scenario)%6)
				state.distinct[key] = uint64(1 + (scenario*19+i*23+keyIndex*11)%int(rows))
				if (scenario+i+keyIndex)%5 != 0 {
					state.maxFrequency[key] = uint64(1 + (scenario*13+i*17+keyIndex*7)%int(rows))
				}
			}
			candidates[i] = joinOrderDPRankedState{
				signature: joinOrderStateSignature(state),
				state: state,
			}
		}
		// Include exact duplicate signatures to exercise first-pass
		// representative selection and continuation deduplication.
		if scenario%3 == 0 {
			candidates[candidateCount-1] = candidates[2]
		}
		candidates[0].state.feedbackApplied = false

		for _, capacity := range []int{3, 4, 6, 34, 36, 40} {
			for _, baseline := range []bool{false, true} {
				stableRank := []int{4, 1, 7, 0, 8, 2, 6, 3, 5}
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates}, capacity, baseline, stableRank,
				)
				want := referenceJoinOrderReservation(candidates, capacity, baseline, stableRank)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: optimized reservation differs from reference\ngot=%#v\nwant=%#v",
						scenario, capacity, baseline, got, want)
				}
				states := make([]joinOrderDPState, len(candidates))
				for i := range candidates {
					states[i] = candidates[i].state
				}
				stateSourceGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{
						states: states,
						workspace: new(joinOrderSignatureWorkspace),
					}, capacity, baseline, stableRank,
				)
				if !reflect.DeepEqual(stateSourceGot, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: state-source reservation differs from reference", scenario, capacity, baseline)
				}

				permuted := append([]joinOrderDPRankedState(nil), candidates...)
				random := rand.New(rand.NewSource(int64(scenario*1000 + capacity*10)))
				random.Shuffle(len(permuted), func(i, j int) {
					permuted[i], permuted[j] = permuted[j], permuted[i]
				})
				permutedGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: permuted}, capacity, baseline, stableRank,
				)
				if !reflect.DeepEqual(permutedGot, got) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: input permutation changed optimized reservation", scenario, capacity, baseline)
				}
				permutedWant := referenceJoinOrderReservation(permuted, capacity, baseline, stableRank)
				if !reflect.DeepEqual(permutedGot, permutedWant) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: permuted optimized reservation differs from reference", scenario, capacity, baseline)
				}

			}
		}
	}
}


// TestJoinOrderReservationCrossStageWinnerPrecedence covers candidates that
// win several independent reservation dimensions, as well as candidates that
// win only one dimension. It compares the optimized implementation with the
// independent full-scan reference at both linear and heap frontier sizes.
func TestJoinOrderReservationCrossStageWinnerPrecedence(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 40)
	for i := range candidates {
		state := joinOrderDPState{
			work: uint64(100 + i*13),
			rows: uint64(500 + i*37),
			order: []int{i % 8, (i*3 + 1) % 8},
			confidenceLineage: uint16(1 + i%7),
			distinct: make(map[string]uint64),
			maxFrequency: make(map[string]uint64),
			feedbackApplied: true,
		}
		state.distinct["ndv-shared"] = uint64(10 + i)
		state.distinct["skew-shared"] = uint64(5 + (i*7)%31)
		state.maxFrequency["skew-shared"] = uint64(1 + (i*11)%43)
		state.distinct["skew-exclusive"] = uint64(1 + i)
		state.distinct[fmt.Sprintf("sparse-%d", i%4)] = uint64(2 + i%9)
		// Candidate 7 wins confidence and smallest rows; candidates 11
		// and 19 create distinct NDV and skew winners. Other candidates
		// provide independent per-key winners and tie opportunities.
		switch i {
		case 7:
			state.confidenceLineage = 0
			state.rows = 1
			state.distinct["ndv-shared"] = 10000
			state.distinct["skew-shared"] = 100
			state.maxFrequency["skew-shared"] = 1
		case 11:
			state.distinct["ndv-shared"] = 20000
			state.rows = 9000
		case 19:
			state.distinct["skew-shared"] = 200
			state.maxFrequency["skew-shared"] = 1
			state.rows = 10000
			state.maxFrequency["skew-exclusive"] = 1
		case 23:
			state.maxFrequency["skew-shared"] = 0 // NDV only; not a skew winner.
		}
		candidates[i] = joinOrderDPRankedState{state: state}
		candidates[i].signature = joinOrderStateSignature(state)
	}
	// Candidate zero is a protected baseline and remains a possible winner
	// only when its statistics genuinely beat the other candidates.
	candidates[0].state.feedbackApplied = false
	candidates[0].signature = joinOrderStateSignature(candidates[0].state)

	for _, capacity := range []int{3, 6, 34, 36} {
		for _, baseline := range []bool{false, true} {
			stableRank := []int{3, 1, 6, 0, 7, 2, 5, 4}
			got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: candidates}, capacity, baseline, stableRank,
			)
			want := referenceJoinOrderReservation(candidates, capacity, baseline, stableRank)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("capacity=%d baseline=%t: cross-stage winner reservation differs from reference", capacity, baseline)
			}
			permuted := append([]joinOrderDPRankedState(nil), candidates...)
			seed := int64(capacity * 100)
			if baseline {
				seed++
			}
			rand.New(rand.NewSource(seed)).Shuffle(len(permuted), func(i, j int) {
				permuted[i], permuted[j] = permuted[j], permuted[i]
			})
			permutedGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: permuted}, capacity, baseline, stableRank,
			)
			if !reflect.DeepEqual(permutedGot, got) {
				t.Fatalf("capacity=%d baseline=%t: cross-stage winner result depends on input order", capacity, baseline)
			}
			if !reflect.DeepEqual(permutedGot, referenceJoinOrderReservation(permuted, capacity, baseline, stableRank)) {
				t.Fatalf("capacity=%d baseline=%t: permuted cross-stage result differs from reference", capacity, baseline)
			}
		}
	}
}


package runtime

import (
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// hasEmptyJoinOrderRankedSignature reports whether any candidate is missing a
// cached signature. Tests are allowed to build ranked candidates from states
// only, because the production source derives signatures lazily.
func hasEmptyJoinOrderRankedSignature(candidates []joinOrderDPRankedState) bool {
	for i := range candidates {
		if candidates[i].signature == "" {
			return true
		}
	}
	return false
}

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
	// The production source memoizes signatures lazily, so callers are allowed
	// to hand it ranked candidates without cached signatures. Normalize here:
	// the reference must derive the same signatures independently instead of
	// keying retention and the per-key deduplication on empty strings.
	if hasEmptyJoinOrderRankedSignature(candidates) {
		normalized := make([]joinOrderDPRankedState, len(candidates))
		copy(normalized, candidates)
		for i := range normalized {
			if normalized[i].signature == "" {
				normalized[i].signature = joinOrderStateSignature(normalized[i].state)
			}
		}
		candidates = normalized
	}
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
	// Reuse one workspace across changing source permutations, capacities,
	// and reservation settings. This exercises scratch-buffer lifecycle and
	// source-index signature memoization independently of candidate order.
	reusedWorkspace := new(joinOrderSignatureWorkspace)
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
				stateSourceWithoutWorkspace := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states},
					capacity, baseline, stableRank,
				)
				if !reflect.DeepEqual(stateSourceWithoutWorkspace, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: state-source reservation without workspace differs from reference", scenario, capacity, baseline)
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
				permutedStates := make([]joinOrderDPState, len(permuted))
				for index := range permuted {
					permutedStates[index] = permuted[index].state
				}
				reusedStateSource := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{
						states: permutedStates,
						workspace: reusedWorkspace,
					}, capacity, baseline, stableRank,
				)
				if !reflect.DeepEqual(reusedStateSource, permutedWant) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: reused-workspace state-source reservation differs from permuted reference",
						scenario, capacity, baseline)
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



// TestJoinOrderReservationDuplicateWinnersAndSparseStatistics exercises
// candidates that win many independent keys, while zero and incomplete
// statistics must not become skew winners. The independent reference performs
// full scans and deduplicates only after collecting per-key winners.
func TestJoinOrderReservationDuplicateWinnersAndSparseStatistics(t *testing.T) {
	const keyCount = 9
	candidates := make([]joinOrderDPRankedState, 40)
	for i := range candidates {
		state := joinOrderDPState{
			work: uint64(1000 + i*31),
			rows: uint64(10000 + i*97),
			order: []int{i % 8, (i*5 + 1) % 8},
			confidenceLineage: uint16(1 + i%5),
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
			feedbackApplied: i != 0,
		}
		for k := 0; k < keyCount; k++ {
			key := fmt.Sprintf("multi-winner-%02d", k)
			state.distinct[key] = uint64(10 + i + k)
			state.maxFrequency[key] = uint64(20 + i + k)
		}
		// One candidate is the NDV winner on every key; another is the
		// low-skew winner on every key. Each should consume one slot only.
		if i == 5 {
			for k := 0; k < keyCount; k++ {
				key := fmt.Sprintf("multi-winner-%02d", k)
				state.distinct[key] = 1 << 40
			}
		}
		if i == 7 {
			for k := 0; k < keyCount; k++ {
				key := fmt.Sprintf("multi-winner-%02d", k)
				state.distinct[key] = 1 << 39
				state.maxFrequency[key] = 1
			}
		}
		candidates[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	// Candidate zero remains the baseline. Add deliberately incomplete and
	// zero-valued statistics that must be ignored by the skew-winner stage.
	for _, fixture := range []struct {
		index int
		rows uint64
		ndv uint64
		frequency uint64
	}{
		{11, 0, 100, 1},
		{12, 100, 0, 1},
		{13, 100, 100, 0},
	} {
		state := candidates[fixture.index].state
		state.rows = fixture.rows
		key := "invalid-statistics"
		state.distinct[key] = fixture.ndv
		state.maxFrequency[key] = fixture.frequency
		candidates[fixture.index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	// Add extreme but valid values to exercise reservation's comparison path.
	state := candidates[21].state
	state.rows = math.MaxUint64
	state.distinct["extreme"] = math.MaxUint64 - 1
	state.maxFrequency["extreme"] = math.MaxUint64 - 2
	candidates[21] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}

	for _, capacity := range []int{3, 6, 34, 36} {
		for _, baseline := range []bool{false, true} {
			stableRank := []int{4, 1, 7, 0, 6, 2, 5, 3}
			got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: candidates}, capacity, baseline, stableRank,
			)
			want := referenceJoinOrderReservation(candidates, capacity, baseline, stableRank)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("capacity=%d baseline=%t: duplicate-winner/sparse-statistics result differs from reference", capacity, baseline)
			}
			permuted := append([]joinOrderDPRankedState(nil), candidates...)
			seed := int64(156900 + capacity)
			if baseline { seed++ }
			rand.New(rand.NewSource(seed)).Shuffle(len(permuted), func(i, j int) {
				permuted[i], permuted[j] = permuted[j], permuted[i]
			})
			permutedGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: permuted}, capacity, baseline, stableRank,
			)
			if !reflect.DeepEqual(permutedGot, got) {
				t.Fatalf("capacity=%d baseline=%t: duplicate-winner result changed after input shuffle", capacity, baseline)
			}
			if !reflect.DeepEqual(permutedGot, referenceJoinOrderReservation(permuted, capacity, baseline, stableRank)) {
				t.Fatalf("capacity=%d baseline=%t: shuffled duplicate-winner result differs from reference", capacity, baseline)
			}
		}
	}
}


// TestJoinOrderReservationRankedSourceWithoutPrecomputedSignatures verifies
// that sparse signature memoization still produces the independent reference
// result when ranked candidates arrive without cached signatures.
func TestJoinOrderReservationRankedSourceWithoutPrecomputedSignatures(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 48)
	for i := range candidates {
		state := joinOrderDPState{
			work: uint64(100 + i*7),
			rows: uint64(1000 + i*19),
			order: []int{i % 9, (i*5 + 2) % 9},
			confidenceLineage: uint16(1 + i%6),
			distinct: map[string]uint64{
				"customer": uint64(10 + i),
				"region": uint64(20 + (i*3)%37),
			},
			maxFrequency: map[string]uint64{
				"customer": uint64(3 + i%11),
				"region": uint64(2 + (i*7)%13),
			},
			feedbackApplied: i != 0,
		}
		candidates[i] = joinOrderDPRankedState{state: state}
	}
	for _, capacity := range []int{3, 6, 12, 32} {
		for _, baseline := range []bool{false, true} {
			got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: candidates}, capacity, baseline, nil,
			)
			want := referenceJoinOrderReservation(candidates, capacity, baseline, nil)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("capacity=%d baseline=%t: ranked source without signatures differs from reference", capacity, baseline)
			}
		}
	}
}


func TestJoinOrderReservationPerKeyWinnerAtSourceIndexZero(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 40)
	for i := range candidates {
		state := joinOrderDPState{
			work: uint64(i + 1),
			rows:  uint64(100 + i),
			order: []int{i % 7, (i + 2) % 7},
			distinct: map[string]uint64{"shared-key": 10},
			maxFrequency: map[string]uint64{"shared-key": uint64(100 + i)},
			feedbackApplied: true,
		}
		if i == 0 {
			// Index zero must remain representable after switching the map's
			// zero value to mean "no per-key winner".
			state.work = 10000
			state.rows = 10000
			state.distinct["shared-key"] = 10000
			state.maxFrequency["shared-key"] = 1
			state.confidenceLineage = 0
		} else {
			state.confidenceLineage = uint16(i % 8)
		}
		candidates[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	for _, baseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: candidates}, 3, baseline, nil,
		)
		want := referenceJoinOrderReservation(candidates, 3, baseline, nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("baseline=%t: index-zero per-key winner differs from reference", baseline)
		}
		if _, exists := got[candidates[0].signature]; !exists {
			t.Fatalf("baseline=%t: index-zero NDV/skew winner was not reserved", baseline)
		}
	}
}


func TestJoinOrderReservationCapacityIgnoresFrequencyOnlyKeys(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 48)
	for i := range candidates {
		state := joinOrderDPState{
			work: uint64(i + 1),
			rows: uint64(5000 + i*31),
			order: []int{i % 11, (i*3 + 1) % 11},
			distinct: make(map[string]uint64, 4),
			maxFrequency: make(map[string]uint64, 260),
			confidenceLineage: uint16(i % 7),
			feedbackApplied: i%5 != 0,
		}
		for keyIndex := 0; keyIndex < 4; keyIndex++ {
			key := fmt.Sprintf("join-key-%02d", keyIndex)
			state.distinct[key] = uint64(100 + i + keyIndex)
			state.maxFrequency[key] = uint64(2 + (i+keyIndex)%19)
		}
		for keyIndex := 0; keyIndex < 256; keyIndex++ {
			state.maxFrequency[fmt.Sprintf("frequency-only-%03d", keyIndex)] = uint64(1 + keyIndex%13)
		}
		candidates[i] = joinOrderDPRankedState{state: state}
	}
	for _, baseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: candidates}, 8, baseline, nil,
		)
		want := referenceJoinOrderReservation(candidates, 8, baseline, nil)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("baseline=%t: frequency-only keys changed reservation result", baseline)
		}
	}
}

// TestJoinOrderReservationLargeCandidateSourcesWithoutWorkspace exercises
// the sparse-winner signature path at larger source sizes. The production
// state-backed source has no workspace or bounded signature cache; the
// independent reference receives pre-ranked candidates with stable
// signatures so it does not share the production lookup path.
func TestJoinOrderReservationLargeCandidateSourcesWithoutWorkspace(t *testing.T) {
	for _, candidateCount := range []int{128, 256, 512, 1024} {
		t.Run(fmt.Sprintf("candidates_%04d", candidateCount), func(t *testing.T) {
			states := make([]joinOrderDPState, candidateCount)
			ranked := make([]joinOrderDPRankedState, candidateCount)
			for i := range states {
				rows := uint64(10000 + i*13)
				state := joinOrderDPState{
					work: uint64(1 + (i*37)%candidateCount),
					rows: rows,
					order: []int{i % 16, (i*7 + 3) % 16},
					confidenceLineage: uint16(i % 16),
					distinct: make(map[string]uint64, 12),
					maxFrequency: make(map[string]uint64, 12),
					feedbackApplied: i%7 != 0,
				}
				for keyIndex := 0; keyIndex < 12; keyIndex++ {
					key := fmt.Sprintf("stress-key-%02d", keyIndex)
					state.distinct[key] = uint64(10 + (i*19+keyIndex*23)%candidateCount)
					state.maxFrequency[key] = uint64(1 + (i*11+keyIndex*5)%97)
				}
				// Force deterministic cross-key winner overlap and frequent
				// stable-rank tie breaks without making every signature equal.
				if i%53 == 0 {
					for keyIndex := 0; keyIndex < 12; keyIndex++ {
						key := fmt.Sprintf("stress-key-%02d", keyIndex)
						state.distinct[key] = rows
						state.maxFrequency[key] = 1
					}
				}
				states[i] = state
				ranked[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
			}

			stableRank := make([]int, 16)
			for i := range stableRank {
				stableRank[i] = (i*5 + 3) % 16
			}
			for _, capacity := range []int{16, 64} {
				for _, baseline := range []bool{false, true} {
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{states: states},
						capacity, baseline, stableRank,
					)
					want := referenceJoinOrderReservation(ranked, capacity, baseline, stableRank)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("capacity=%d baseline=%t: large no-workspace source differs from independent reference", capacity, baseline)
					}
				}
			}
		})
	}
}

// TestJoinOrderReservationHighKeyCardinalityMatchesReference stresses the
// per-key winner and continuation indexes with many future equality keys.
// The production path deliberately has no Workspace or bounded signature
// cache; the reference uses precomputed signatures and a separate full scan.
func TestJoinOrderReservationHighKeyCardinalityMatchesReference(t *testing.T) {
	for _, candidateCount := range []int{128, 512} {
		for _, keyCount := range []int{32, 128, 256} {
			t.Run(fmt.Sprintf("candidates_%d/keys_%d", candidateCount, keyCount), func(t *testing.T) {
				states := make([]joinOrderDPState, candidateCount)
				ranked := make([]joinOrderDPRankedState, candidateCount)
				for candidateIndex := range states {
					rows := uint64(100000 + candidateIndex*17)
					state := joinOrderDPState{
						work: uint64(1 + (candidateIndex*37)%candidateCount),
						rows: rows,
						order: []int{candidateIndex % 16, (candidateIndex*7 + 3) % 16},
						confidenceLineage: uint16(candidateIndex % 16),
						distinct: make(map[string]uint64, keyCount),
						maxFrequency: make(map[string]uint64, keyCount),
						feedbackApplied: candidateIndex%9 != 0,
					}
					for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
						key := fmt.Sprintf("wide-key-%03d", keyIndex)
						// Winner groups overlap across keys, while deterministic
						// ties exercise the stable candidate comparison.
						winner := (keyIndex * 7) % candidateCount
						ndv := uint64(10 + (candidateIndex*19+keyIndex*23)%candidateCount)
						frequency := uint64(2 + (candidateIndex*11+keyIndex*5)%97)
						if candidateIndex == winner {
							ndv = rows
							frequency = 1
						}
						state.distinct[key] = ndv
						state.maxFrequency[key] = frequency
					}
					states[candidateIndex] = state
					ranked[candidateIndex] = joinOrderDPRankedState{
						state: state, signature: joinOrderStateSignature(state),
					}
				}
				stableRank := make([]int, 16)
				for i := range stableRank {
					stableRank[i] = (i*5 + 3) % 16
				}
				for _, capacity := range []int{16, 64} {
					for _, baseline := range []bool{false, true} {
						got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							joinOrderFrontierCandidateSource{states: states},
							capacity, baseline, stableRank,
						)
						want := referenceJoinOrderReservation(ranked, capacity, baseline, stableRank)
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("capacity=%d baseline=%t: high-key source differs from independent reference", capacity, baseline)
						}
					}
				}
			})
		}
	}
}

// TestJoinOrderReservationSkewWinnerUsesIndependentBigIntOracle verifies
// that the reservation pass selects the exact minimum frequency*NDV/rows
// candidate even when both numerator factors overflow uint64. The oracle uses
// arbitrary-precision cross products and does not call the production ratio
// comparator.
func TestJoinOrderReservationSkewWinnerUsesIndependentBigIntOracle(t *testing.T) {
	const candidateCount = 40
	states := make([]joinOrderDPState, candidateCount)

	for index := range states {
		ndv := uint64(1000 + index)
		frequency := uint64(1000 + index)
		work := uint64(index + 1)
		if index == 1 {
			ndv, frequency, work = ^uint64(0), ^uint64(0), 10000
		}
		if index == 2 {
			ndv, frequency, work = 1, 1, 20000
		}
		states[index] = joinOrderDPState{
			work: work,
			rows: ^uint64(0),
			order: []int{index},
			confidenceLineage: 1,
			distinct: map[string]uint64{"future-key": ndv},
			maxFrequency: map[string]uint64{"future-key": frequency},
			feedbackApplied: true,
		}
	}
	states[0].confidenceLineage = 0

	// Independently identify the minimum exact ratio by cross multiplication.
	best := -1
	for index, state := range states {
		frequency := state.maxFrequency["future-key"]
		ndv := state.distinct["future-key"]
		if frequency == 0 || ndv == 0 || state.rows == 0 {
			continue
		}
		if best < 0 {
			best = index
			continue
		}
		current := states[best]
		left := new(big.Int).SetUint64(frequency)
		left.Mul(left, new(big.Int).SetUint64(ndv))
		left.Mul(left, new(big.Int).SetUint64(current.rows))
		right := new(big.Int).SetUint64(current.maxFrequency["future-key"])
		right.Mul(right, new(big.Int).SetUint64(current.distinct["future-key"]))
		right.Mul(right, new(big.Int).SetUint64(state.rows))
		if left.Cmp(right) < 0 ||
			(left.Cmp(right) == 0 && compareJoinOrderDPStateRank(state, current, nil) < 0) {
			best = index
		}
	}
	if best != 2 {
		t.Fatalf("independent big.Int oracle selected candidate %d, want 2", best)
	}

	for _, baseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: states}, 3, baseline, nil,
		)
		if _, exists := got[joinOrderStateSignature(states[best])]; !exists {
			t.Fatalf("baseline=%t: exact skew winner %d was not reserved", baseline, best)
		}
		if _, exists := got[joinOrderStateSignature(states[1])]; !exists {
			t.Fatalf("baseline=%t: independent high-NDV winner was not reserved", baseline)
		}
		if _, exists := got[joinOrderStateSignature(states[0])]; !exists {
			t.Fatalf("baseline=%t: strongest-confidence/minimum-row candidate was not retained", baseline)
		}
	}
}

// TestJoinOrderReservationLargeRandomizedFrontiersMatchReference expands the
// independent-reference matrix to larger, tie-heavy candidate sets. Low-cardinality
// work/order ranks force the reservation path to exercise lexical signature
// tie-breaks, while sparse key statistics and exact duplicates stress winner
// deduplication and source-index memoization.
func TestJoinOrderReservationLargeRandomizedFrontiersMatchReference(t *testing.T) {
	const (
		scenarios = 18
		candidateCount = 192
		keyCount = 16
	)
	random := rand.New(rand.NewSource(0x1635a11))
	stableRank := []int{7, 2, 10, 0, 5, 9, 1, 11, 4, 8, 3, 6}
	reusedWorkspace := new(joinOrderSignatureWorkspace)

	for scenario := 0; scenario < scenarios; scenario++ {
		candidates := make([]joinOrderDPRankedState, candidateCount)
		for index := range candidates {
			rows := uint64(1 + random.Intn(1_000_000))
			state := joinOrderDPState{
				work: uint64(1 + random.Intn(9)),
				rows: rows,
				order: []int{random.Intn(12), random.Intn(12), random.Intn(12)},
				confidenceLineage: uint16(random.Intn(16)),
				distinct: make(map[string]uint64, 8),
				maxFrequency: make(map[string]uint64, 8),
				feedbackApplied: index != 0,
			}
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				if random.Intn(4) == 0 {
					continue
				}
				key := fmt.Sprintf("random-key-%02d", keyIndex)
				ndv := uint64(1 + random.Intn(100_000))
				state.distinct[key] = ndv
				switch random.Intn(7) {
				case 0:
					state.maxFrequency[key] = 0
				case 1:
					state.maxFrequency[key] = math.MaxUint64 - uint64(random.Intn(100))
				default:
					state.maxFrequency[key] = uint64(1 + random.Intn(100_000))
				}
			}
			candidates[index] = joinOrderDPRankedState{
				state: state,
				signature: joinOrderStateSignature(state),
			}
			if index > 0 && index%31 == 0 {
				candidates[index] = candidates[random.Intn(index)]
			}
		}
		candidates[0].state.feedbackApplied = false
		candidates[0].signature = joinOrderStateSignature(candidates[0].state)

		states := make([]joinOrderDPState, len(candidates))
		for index := range candidates {
			states[index] = candidates[index].state
		}
		for _, capacity := range []int{8, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, stableRank)
				rankedGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates},
					capacity, reserveBaseline, stableRank,
				)
				if !reflect.DeepEqual(rankedGot, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: ranked result differs from independent reference",
						scenario, capacity, reserveBaseline)
				}
				workspaceGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states, workspace: reusedWorkspace},
					capacity, reserveBaseline, stableRank,
				)
				if !reflect.DeepEqual(workspaceGot, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: reused-workspace result differs from independent reference",
						scenario, capacity, reserveBaseline)
				}
				withoutWorkspaceGot := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states},
					capacity, reserveBaseline, stableRank,
				)
				if !reflect.DeepEqual(withoutWorkspaceGot, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: no-workspace result differs from independent reference",
						scenario, capacity, reserveBaseline)
				}
			}
		}
	}
}

// TestJoinOrderReservationSingleKeyFastPathMatchesReference verifies the
// allocation-avoiding one-key branch against the independent reservation
// oracle, including cases where the NDV and skew winners are identical or
// distinct and where baseline protection changes available eviction slots.
func TestJoinOrderReservationSingleKeyFastPathMatchesReference(t *testing.T) {
	for scenario := 0; scenario < 12; scenario++ {
		candidates := make([]joinOrderDPRankedState, 72)
		for index := range candidates {
			rows := uint64(100 + (index*97+scenario*31)%9000)
			state := joinOrderDPState{
				work: uint64(1 + (index*7+scenario)%23),
				rows: rows,
				order: []int{index % 11, (index*3 + scenario) % 11},
				confidenceLineage: uint16((index*5 + scenario) % 16),
				distinct: map[string]uint64{
					"only-key": uint64(1 + (index*131+scenario*17)%12000),
				},
				maxFrequency: map[string]uint64{
					"only-key": uint64(1 + (index*43+scenario*19)%int(rows)),
				},
				feedbackApplied: index != 0,
			}
			if index%13 == 0 {
				state.maxFrequency["only-key"] = 0
			}
			candidates[index] = joinOrderDPRankedState{state: state}
			candidates[index].signature = joinOrderStateSignature(state)
		}
		candidates[0].state.feedbackApplied = false
		candidates[0].signature = joinOrderStateSignature(candidates[0].state)

		for _, capacity := range []int{3, 8, 24, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates},
					capacity, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("scenario=%d capacity=%d baseline=%t: single-key fast path differs from reference",
						scenario, capacity, reserveBaseline)
				}
			}
		}
	}
}

// TestJoinOrderReservationUniformWinnerStagesMatchReference exercises the
// multi-key fast path where every key chooses the same candidate independently
// for NDV and skew. The two stages are intentionally tested with both shared
// and distinct winners to preserve their separate protection semantics.
func TestJoinOrderReservationUniformWinnerStagesMatchReference(t *testing.T) {
	for _, distinctStageWinners := range []bool{false, true} {
		candidates := make([]joinOrderDPRankedState, 96)
		for index := range candidates {
			rows := uint64(10000 + index*101)
			state := joinOrderDPState{
				work: uint64(1 + index%17),
				rows: rows,
				order: []int{index % 13, (index*5 + 3) % 13},
				confidenceLineage: uint16(index % 8),
				distinct: make(map[string]uint64, 128),
				maxFrequency: make(map[string]uint64, 128),
				feedbackApplied: index != 0,
			}
			for keyIndex := 0; keyIndex < 128; keyIndex++ {
				key := fmt.Sprintf("uniform-key-%03d", keyIndex)
				state.distinct[key] = uint64(10 + index + keyIndex)
				state.maxFrequency[key] = uint64(rows)
			}
			candidates[index] = joinOrderDPRankedState{state: state}
		}
		// Candidate 17 wins NDV for every key. It also wins skew unless the
		// fixture deliberately assigns that stage to candidate 29.
		for keyIndex := 0; keyIndex < 128; keyIndex++ {
			key := fmt.Sprintf("uniform-key-%03d", keyIndex)
			state := candidates[17].state
			state.rows = math.MaxUint64
			state.distinct[key] = 1 << 40
			state.maxFrequency[key] = 1
			candidates[17].state = state
		}
		if distinctStageWinners {
			for keyIndex := 0; keyIndex < 128; keyIndex++ {
				key := fmt.Sprintf("uniform-key-%03d", keyIndex)
				state := candidates[29].state
				state.rows = math.MaxUint64
				state.distinct[key] = 1 << 39
				state.maxFrequency[key] = 1
				candidates[29].state = state
			}
		}
		for index := range candidates {
			candidates[index].signature = joinOrderStateSignature(candidates[index].state)
		}
		candidates[0].state.feedbackApplied = false
		candidates[0].signature = joinOrderStateSignature(candidates[0].state)

		for _, capacity := range []int{8, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates},
					capacity, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("distinctStageWinners=%t capacity=%d baseline=%t: uniform winner stages differ from reference",
						distinctStageWinners, capacity, reserveBaseline)
				}
			}
		}
	}
}

// TestJoinOrderReservationManyDistinctWinnerIndexesMatchReference forces
// each equality key to select a different source candidate. This covers the
// promoted source-index and Signature maps, including independent NDV/skew
// winner collection, against the full-scan oracle.
func TestJoinOrderReservationManyDistinctWinnerIndexesMatchReference(t *testing.T) {
	const (
		candidateCount = 128
		keyCount = 128
	)
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for index := range candidates {
		state := joinOrderDPState{
			work: uint64(1 + index%23),
			rows: math.MaxUint64,
			order: []int{index % 19, (index*11 + 3) % 19},
			confidenceLineage: uint16(index % 8),
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
			feedbackApplied: index != 0,
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("many-winner-key-%03d", keyIndex)
			state.distinct[key] = uint64(100 + index)
			state.maxFrequency[key] = math.MaxUint64
			if index == keyIndex {
				state.distinct[key] = 1 << 40
				state.maxFrequency[key] = 1
			}
		}
		candidates[index] = joinOrderDPRankedState{state: state}
		candidates[index].signature = joinOrderStateSignature(state)
	}
	candidates[0].state.feedbackApplied = false
	candidates[0].signature = joinOrderStateSignature(candidates[0].state)

	for _, capacity := range []int{8, 32, 64} {
		for _, reserveBaseline := range []bool{false, true} {
			want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
			got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: candidates},
				capacity, reserveBaseline, nil,
			)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("capacity=%d baseline=%t: many distinct winner indexes differ from independent reference",
					capacity, reserveBaseline)
			}
		}
	}
}

// TestJoinOrderReservationSmallDistinctWinnerSetMatchesReference forces
// 128 equality keys to select only three distinct candidate indexes. It
// exercises the bounded linear-deduplication path rather than the uniform
// winner shortcut, and checks both reservation stages against the oracle.
// TestJoinOrderReservationSmallDistinctWinnerSetMatchesReference forces
// 128 equality keys to select three, four, or five distinct candidate indexes.
// It exercises both sides of the inline winner-index promotion threshold.
func TestJoinOrderReservationSmallDistinctWinnerSetMatchesReference(t *testing.T) {
	for _, winnerCount := range []int{3, 4, 5} {
		t.Run(fmt.Sprintf("winners_%d", winnerCount), func(t *testing.T) {
			const (
				candidateCount = 96
				keyCount = 128
			)
			candidates := make([]joinOrderDPRankedState, candidateCount)
			for index := range candidates {
				state := joinOrderDPState{
					work: uint64(1 + index%19),
					rows: math.MaxUint64,
					order: []int{index % 17, (index*7 + 2) % 17},
					confidenceLineage: uint16(index % 8),
					distinct: make(map[string]uint64, keyCount),
					maxFrequency: make(map[string]uint64, keyCount),
					feedbackApplied: index != 0,
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("partial-key-%03d", keyIndex)
					state.distinct[key] = uint64(100 + index)
					state.maxFrequency[key] = math.MaxUint64
					if index == keyIndex%winnerCount {
						state.distinct[key] = 1 << 40
						state.maxFrequency[key] = 1
					}
				}
				candidates[index] = joinOrderDPRankedState{state: state}
				candidates[index].signature = joinOrderStateSignature(state)
			}
			candidates[0].state.feedbackApplied = false
			candidates[0].signature = joinOrderStateSignature(candidates[0].state)

			for _, capacity := range []int{8, 32, 64} {
				for _, reserveBaseline := range []bool{false, true} {
					want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{ranked: candidates},
						capacity, reserveBaseline, nil,
					)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("winnerCount=%d capacity=%d baseline=%t: bounded path differs from independent reference",
							winnerCount, capacity, reserveBaseline)
					}
				}
			}
		})
	}
}

// TestJoinOrderReservationManyDistinctWinnerIndexesPermutationInvariant
// verifies that source-index deduplication and Signature-cache promotion do
// not depend on the iteration order of the candidate source. Every key has a
// distinct NDV/skew winner; duplicate states force Signature-level dedup to
// remain independently relevant after source-index deduplication.
func TestJoinOrderReservationManyDistinctWinnerIndexesPermutationInvariant(t *testing.T) {
	const (
		candidateCount = 160
		keyCount = 64
		permutations = 12
	)
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for index := range candidates {
		state := joinOrderDPState{
			work: uint64(1 + index%23),
			rows: math.MaxUint64,
			order: []int{index % 19, (index*11 + 3) % 19},
			confidenceLineage: uint16(index % 8),
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
			feedbackApplied: index != 0,
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("permuted-winner-key-%03d", keyIndex)
			state.distinct[key] = uint64(100 + index)
			state.maxFrequency[key] = math.MaxUint64
			if index == keyIndex*2 {
				state.distinct[key] = 1 << 40
				state.maxFrequency[key] = 1
			}
		}
		candidates[index] = joinOrderDPRankedState{state: state}
		candidates[index].signature = joinOrderStateSignature(state)
	}
	// Add exact duplicate states at different source indexes. They must be
	// deduplicated by Signature without changing the selected frontier.
	for index := keyCount * 2; index < candidateCount; index++ {
		source := index - keyCount*2
		candidates[index] = candidates[source]
	}
	candidates[0].state.feedbackApplied = false
	candidates[0].signature = joinOrderStateSignature(candidates[0].state)

	// Establish canonical outputs from the unshuffled source. Each shuffled
	// production result must match both its independent oracle and this
	// canonical result; this catches accidental dependence on map iteration
	// or candidate-source order even if the oracle shares that dependence.
	canonical := make(map[string]map[string]joinOrderDPState)
	for _, capacity := range []int{8, 32, 64} {
		for _, reserveBaseline := range []bool{false, true} {
			key := fmt.Sprintf("%d/%t", capacity, reserveBaseline)
			canonical[key] = referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
		}
	}

	random := rand.New(rand.NewSource(0x1642))
	for permutation := 0; permutation < permutations; permutation++ {
		order := random.Perm(candidateCount)
		shuffled := make([]joinOrderDPRankedState, candidateCount)
		for index, sourceIndex := range order {
			shuffled[index] = candidates[sourceIndex]
		}
		states := make([]joinOrderDPState, len(shuffled))
		for index := range shuffled {
			states[index] = shuffled[index].state
		}
		sources := []struct {
			name string
			source joinOrderFrontierCandidateSource
		}{
			{name: "ranked", source: joinOrderFrontierCandidateSource{ranked: shuffled}},
			{name: "state-workspace", source: joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}},
			{name: "state-no-workspace", source: joinOrderFrontierCandidateSource{states: states}},
		}
		for _, candidateSource := range sources {
			for _, capacity := range []int{8, 32, 64} {
				for _, reserveBaseline := range []bool{false, true} {
					want := referenceJoinOrderReservation(shuffled, capacity, reserveBaseline, nil)
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						candidateSource.source, capacity, reserveBaseline, nil,
					)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("source=%s permutation=%d capacity=%d baseline=%t: shuffled source differs from independent reference",
							candidateSource.name, permutation, capacity, reserveBaseline)
					}
					if candidateSource.name == "ranked" {
						canonicalKey := fmt.Sprintf("%d/%t", capacity, reserveBaseline)
						if !reflect.DeepEqual(got, canonical[canonicalKey]) {
							t.Fatalf("permutation=%d capacity=%d baseline=%t: shuffled result differs from canonical source order",
								permutation, capacity, reserveBaseline)
						}
					}
				}
			}
		}
	}
}

// TestJoinOrderReservationWithoutEqualityKeysMatchesReference verifies
// that candidates with no distinct-key statistics still receive confidence
// and minimum-row reservations, while unrelated max-frequency entries do
// not create NDV/skew reservation keys.
func TestJoinOrderReservationWithoutEqualityKeysMatchesReference(t *testing.T) {
	const candidateCount = 96
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for index := range candidates {
		state := joinOrderDPState{
			work: uint64(1 + (index*37)%997),
			rows: uint64(1000 + (index*113)%7919),
			order: []int{index % 23, (index*7 + 5) % 23},
			confidenceLineage: uint16((index * 13) % 32),
			feedbackApplied: index%5 != 0,
			maxFrequency: map[string]uint64{
				"frequency-only-key": uint64(index + 1),
			},
		}
		candidates[index] = joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		}
	}
	candidates[0].state.feedbackApplied = false
	candidates[0].signature = joinOrderStateSignature(candidates[0].state)

	states := make([]joinOrderDPState, candidateCount)
	for index := range candidates {
		states[index] = candidates[index].state
	}
	sources := []struct {
		name string
		source joinOrderFrontierCandidateSource
	}{
		{name: "ranked", source: joinOrderFrontierCandidateSource{ranked: candidates}},
		{name: "state-workspace", source: joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}},
		{name: "state-no-workspace", source: joinOrderFrontierCandidateSource{states: states}},
	}
	for _, candidateSource := range sources {
		for _, capacity := range []int{8, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					candidateSource.source, capacity, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("source=%s capacity=%d baseline=%t: empty-key fast path differs from independent reference",
						candidateSource.name, capacity, reserveBaseline)
				}
			}
		}
	}
}


// TestJoinOrderReservationNDVOnlySkipsSkewEvidenceMatchesReference verifies
// that omitting frequency histograms does not alter NDV reservations. The
// fixture deliberately gives every candidate several distinct-key entries
// while leaving maxFrequency nil, exercising the per-candidate skew bypass.
func TestJoinOrderReservationNDVOnlySkipsSkewEvidenceMatchesReference(t *testing.T) {
	const candidateCount, keyCount = 128, 96
	candidates := make([]joinOrderDPRankedState, candidateCount)
	states := make([]joinOrderDPState, candidateCount)
	for index := range candidates {
		state := joinOrderDPState{
			work: uint64(1 + (index*29)%997),
			rows: uint64(100 + (index*71)%8191),
			order: []int{index % 29, (index*13 + 7) % 29},
			confidenceLineage: uint16((index * 17) % 32),
			distinct: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("ndv-only-key-%03d", keyIndex)
			state.distinct[key] = uint64(100 + index + keyIndex%7)
			if index == (keyIndex*11)%candidateCount {
				state.distinct[key] = 1 << 40
			}
		}
		candidates[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
		states[index] = state
	}
	sources := []struct {
		name string
		source joinOrderFrontierCandidateSource
	}{
		{name: "ranked", source: joinOrderFrontierCandidateSource{ranked: candidates}},
		{name: "state-workspace", source: joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}},
		{name: "state-no-workspace", source: joinOrderFrontierCandidateSource{states: states}},
	}
	for _, candidateSource := range sources {
		for _, capacity := range []int{8, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					candidateSource.source, capacity, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("source=%s capacity=%d baseline=%t: NDV-only reservation differs from independent reference",
						candidateSource.name, capacity, reserveBaseline)
				}
			}
		}
	}
}

// TestJoinOrderReservationVeryLargeCandidateSourcesMatchReference extends
// candidate-count coverage to 16K/32K states while keeping the equality-key
// domain intentionally small. This isolates candidate-source scaling from
// high-key-cardinality scaling and compares the production path with the
// independent full-scan reservation oracle.
func TestJoinOrderReservationVeryLargeCandidateSourcesMatchReference(t *testing.T) {
	for _, candidateCount := range []int{16384, 32768} {
		t.Run(fmt.Sprintf("candidates_%d", candidateCount), func(t *testing.T) {
			const keyCount = 8
			states := make([]joinOrderDPState, candidateCount)
			ranked := make([]joinOrderDPRankedState, candidateCount)
			for candidateIndex := range states {
				rows := uint64(1_000_000 + candidateIndex*31)
				state := joinOrderDPState{
					work: uint64(1 + (candidateIndex*37)%candidateCount),
					rows: rows,
					order: []int{candidateIndex % 16, (candidateIndex*7 + 3) % 16},
					confidenceLineage: uint16(candidateIndex % 16),
					distinct: make(map[string]uint64, keyCount),
					maxFrequency: make(map[string]uint64, keyCount),
					feedbackApplied: candidateIndex%17 != 0,
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("very-large-key-%02d", keyIndex)
					ndv := uint64(10 + (candidateIndex*19+keyIndex*23)%candidateCount)
					frequency := uint64(2 + (candidateIndex*11+keyIndex*5)%997)
					// Each key has a deterministic preferred candidate. The
					// preferred candidates overlap only periodically, forcing
					// both compact and promoted winner-index collection.
					if candidateIndex == (keyIndex*4093)%candidateCount {
						ndv = rows
						frequency = 1
					}
					state.distinct[key] = ndv
					state.maxFrequency[key] = frequency
				}
				states[candidateIndex] = state
				ranked[candidateIndex] = joinOrderDPRankedState{
					state: state,
					signature: joinOrderStateSignature(state),
				}
			}
			states[0].feedbackApplied = false
			ranked[0].state.feedbackApplied = false
			ranked[0].signature = joinOrderStateSignature(ranked[0].state)

			for _, capacity := range []int{16, 64} {
				for _, reserveBaseline := range []bool{false, true} {
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{states: states},
						capacity, reserveBaseline, nil,
					)
					want := referenceJoinOrderReservation(ranked, capacity, reserveBaseline, nil)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("capacity=%d baseline=%t: very-large candidate source differs from independent reference",
							capacity, reserveBaseline)
					}
				}
			}
		})
	}
}

// TestJoinOrderReservationMixedNDVAndHistogramSourcesMatchReference verifies
// compact NDV winner storage is promoted without losing earlier winners when
// histogram-bearing candidates appear later in the same source. It also
// covers the histogram-first ordering to keep both storage paths equivalent.
func TestJoinOrderReservationMixedNDVAndHistogramSourcesMatchReference(t *testing.T) {
	const candidateCount, keyCount = 96, 48
	for _, histogramStart := range []int{0, 32, candidateCount} {
		t.Run(fmt.Sprintf("histogram_start_%d", histogramStart), func(t *testing.T) {
			candidates := make([]joinOrderDPRankedState, candidateCount)
			states := make([]joinOrderDPState, candidateCount)
			for index := range candidates {
				state := joinOrderDPState{
					work: uint64(1 + (index*31)%997),
					rows: uint64(1000 + (index*73)%9001),
					order: []int{index % 23, (index*7 + 5) % 23},
					confidenceLineage: uint16((index * 11) % 32),
					distinct: make(map[string]uint64, keyCount),
					feedbackApplied: index != 0,
				}
				if index >= histogramStart {
					state.maxFrequency = make(map[string]uint64, keyCount)
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("mixed-evidence-key-%03d", keyIndex)
					state.distinct[key] = uint64(10 + (index*17+keyIndex*29)%5000)
					if index == (keyIndex*13)%candidateCount {
						state.distinct[key] = state.rows
					}
					if state.maxFrequency != nil {
						state.maxFrequency[key] = uint64(1 + (index*19+keyIndex*7)%997)
						if (index+keyIndex)%17 == 0 {
							state.maxFrequency[key] = 0
						}
					}
				}
				candidates[index] = joinOrderDPRankedState{
					state: state,
					signature: joinOrderStateSignature(state),
				}
				states[index] = state
			}
			states[0].feedbackApplied = false
			candidates[0].state.feedbackApplied = false
			candidates[0].signature = joinOrderStateSignature(candidates[0].state)

			sources := []struct {
				name string
				source joinOrderFrontierCandidateSource
			}{
				{name: "ranked", source: joinOrderFrontierCandidateSource{ranked: candidates}},
				{name: "state-workspace", source: joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}},
				{name: "state-no-workspace", source: joinOrderFrontierCandidateSource{states: states}},
			}
			for _, candidateSource := range sources {
				for _, capacity := range []int{8, 32, 64} {
					for _, reserveBaseline := range []bool{false, true} {
						want := referenceJoinOrderReservation(candidates, capacity, reserveBaseline, nil)
						got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							candidateSource.source, capacity, reserveBaseline, nil,
						)
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("histogramStart=%d source=%s capacity=%d baseline=%t: mixed evidence differs from independent reference",
								histogramStart, candidateSource.name, capacity, reserveBaseline)
						}
					}
				}
			}
		})
	}
}

// TestJoinOrderReservationNDVOnlyHighKeyCardinalityMatchesReference scales
// the compact NDV-only path independently along candidate and key dimensions.
// It deliberately omits maxFrequency maps so every per-key winner uses the
// compact storage representation.
func TestJoinOrderReservationNDVOnlyHighKeyCardinalityMatchesReference(t *testing.T) {
	for _, dimensions := range []struct {
		candidates int
		keys int
	}{
		{candidates: 128, keys: 4096},
		{candidates: 64, keys: 8192},
	} {
		t.Run(fmt.Sprintf("candidates_%d_keys_%d", dimensions.candidates, dimensions.keys), func(t *testing.T) {
			keys := make([]string, dimensions.keys)
			for keyIndex := range keys {
				keys[keyIndex] = fmt.Sprintf("ndv-only-wide-key-%05d", keyIndex)
			}
			states := make([]joinOrderDPState, dimensions.candidates)
			ranked := make([]joinOrderDPRankedState, dimensions.candidates)
			for candidateIndex := range states {
				rows := uint64(1_000_000 + candidateIndex*101)
				state := joinOrderDPState{
					work: uint64(1 + (candidateIndex*37)%dimensions.candidates),
					rows: rows,
					order: []int{candidateIndex % 19, (candidateIndex*7 + 3) % 19},
					confidenceLineage: uint16(candidateIndex % 16),
					distinct: make(map[string]uint64, len(keys)),
					feedbackApplied: candidateIndex%11 != 0,
				}
				for keyIndex, key := range keys {
					ndv := uint64(10 + (candidateIndex*29+keyIndex*17)%dimensions.candidates)
					// Assign deterministic high-NDV winners across the key
					// domain, with repeated winner indexes to exercise inline
					// deduplication as well as map promotion.
					if candidateIndex == (keyIndex*31+keyIndex/7)%dimensions.candidates {
						ndv = rows
					}
					state.distinct[key] = ndv
				}
				states[candidateIndex] = state
				ranked[candidateIndex] = joinOrderDPRankedState{
					state: state,
					signature: joinOrderStateSignature(state),
				}
			}
			states[0].feedbackApplied = false
			ranked[0].state.feedbackApplied = false
			ranked[0].signature = joinOrderStateSignature(ranked[0].state)

			for _, capacity := range []int{16, 32} {
				for _, reserveBaseline := range []bool{false, true} {
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{states: states},
						capacity, reserveBaseline, nil,
					)
					want := referenceJoinOrderReservation(ranked, capacity, reserveBaseline, nil)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("capacity=%d baseline=%t: NDV-only high-key source differs from independent reference",
							capacity, reserveBaseline)
					}
				}
			}
		})
	}
}

package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderFrontierSignatureCachePolicyBoundaries(t *testing.T) {
	tests := []struct {
		name string
		candidates int
		limit int
		want bool
	}{
		{name: "empty", candidates: 0, limit: 8, want: false},
		{name: "zero-limit", candidates: 9, limit: 0, want: false},
		{name: "negative-limit", candidates: 9, limit: -1, want: false},
		{name: "all-fit", candidates: 8, limit: 8, want: false},
		{name: "one-over-limit", candidates: 9, limit: 8, want: true},
		{name: "exactly-twice-limit", candidates: 16, limit: 8, want: true},
		{name: "one-over-twice-limit", candidates: 17, limit: 8, want: false},
		{name: "large-source", candidates: 100000, limit: 64, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := shouldCacheJoinOrderFrontierSignatures(test.candidates, test.limit); got != test.want {
				t.Fatalf("shouldCacheJoinOrderFrontierSignatures(%d, %d) = %t, want %t",
					test.candidates, test.limit, got, test.want)
			}
		})
	}
}

func TestJoinOrderFrontierSignatureCachePolicyDoesNotChangeRetention(t *testing.T) {
	for _, candidateCount := range []int{9, 16, 17, 64, 129} {
		states := make([]joinOrderDPState, candidateCount)
		for index := range states {
			states[index] = joinOrderDPState{
				rows: uint64(100 + index*13),
				work: uint64((index*7919)%100003 + 1),
				order: []int{index % 11, (index * 7) % 11},
				distinct: map[string]uint64{
					"customer": uint64(1 + index%97),
					"region": uint64(1 + (index*3)%53),
				},
				maxFrequency: map[string]uint64{
					"customer": uint64(1 + index%7),
				},
			}
		}
		const limit = 8
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
			limit, true, nil,
		)
		want := referenceJoinOrderReservation(
			func() []joinOrderDPRankedState {
				candidates := make([]joinOrderDPRankedState, len(states))
				for index, state := range states {
					candidates[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
				}
				return candidates
			}(),
			limit, true, nil,
		)
		if len(got) != len(want) {
			t.Fatalf("candidates=%d: retained count=%d, reference=%d", candidateCount, len(got), len(want))
		}
		for signature, state := range want {
			if actual, exists := got[signature]; !exists || actual.rows != state.rows || actual.work != state.work {
				t.Fatalf("candidates=%d: missing or changed reference winner for signature %q", candidateCount, signature)
			}
		}
	}
}


func TestJoinOrderFrontierSignatureCacheRetainsEveryVisitedSignature(t *testing.T) {
	states := []joinOrderDPState{
		{rows: 10, work: 1, order: []int{0}, distinct: map[string]uint64{"a": 3}},
		{rows: 20, work: 2, order: []int{1}, distinct: map[string]uint64{"b": 4}},
		{rows: 30, work: 3, order: []int{2}, distinct: map[string]uint64{"c": 5}},
	}
	source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
	source.prepareSignatureCache()

	firstPass := make([]string, len(states))
	for index := range states {
		firstPass[index] = source.at(index).signature
	}
	for index := range states {
		if got := source.at(index).signature; got != firstPass[index] {
			t.Fatalf("candidate %d signature changed across scans: %q != %q", index, got, firstPass[index])
		}
		if source.signatureCache[index] != firstPass[index] {
			t.Fatalf("candidate %d signature was not retained in source cache", index)
		}
	}
}


func TestJoinOrderReservationWinnerOverlapMatchesReference(t *testing.T) {
	for _, winnerSpread := range []int{1, 2, 4, 12} {
		const candidateCount = 24
		const keyCount = 12
		states := make([]joinOrderDPState, candidateCount)
		for candidateIndex := range states {
			state := joinOrderDPState{
				rows: uint64(1000 + candidateIndex*17),
				work: uint64(1 + (candidateIndex*7919)%100003),
				order: []int{candidateIndex % 11, (candidateIndex*7 + 3) % 11},
				distinct: make(map[string]uint64, keyCount),
				maxFrequency: make(map[string]uint64, keyCount),
			}
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("reservation-key-%03d", keyIndex)
				ndv := uint64(10 + (candidateIndex*13+keyIndex*7)%97)
				if candidateIndex == keyIndex%winnerSpread {
					ndv = 1_000_000 + uint64(keyIndex)
				}
				state.distinct[key] = ndv
				state.maxFrequency[key] = uint64(1 + (candidateIndex*3+keyIndex)%11)
			}
			states[candidateIndex] = state
		}

		const limit = 8
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
			limit, true, nil,
		)
		candidates := make([]joinOrderDPRankedState, len(states))
		for index, state := range states {
			candidates[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
		}
		want := referenceJoinOrderReservation(candidates, limit, true, nil)
		if len(got) != len(want) {
			t.Fatalf("winnerSpread=%d: retained count=%d, reference=%d", winnerSpread, len(got), len(want))
		}
		for signature, expected := range want {
			actual, exists := got[signature]
			if !exists || actual.rows != expected.rows || actual.work != expected.work ||
				actual.heuristic != expected.heuristic {
				t.Fatalf("winnerSpread=%d: reservation mismatch for signature %q", winnerSpread, signature)
			}
		}
	}
}


func TestJoinOrderReservationMixedNDVAndHistogramMatchesReference(t *testing.T) {
	const candidateCount = 32
	const keyCount = 16
	states := make([]joinOrderDPState, candidateCount)
	for candidateIndex := range states {
		state := joinOrderDPState{
			rows: uint64(500 + candidateIndex*29),
			work: uint64(3 + (candidateIndex*3571)%90001),
			order: []int{candidateIndex % 13, (candidateIndex*5 + 2) % 13},
			distinct: make(map[string]uint64, keyCount),
		}
		// Alternate NDV-only and histogram-bearing candidates. This forces
		// the compact NDV winner map to be promoted after prior winners exist.
		if candidateIndex%2 == 1 {
			state.maxFrequency = make(map[string]uint64, keyCount/2)
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("mixed-key-%02d", keyIndex)
			state.distinct[key] = uint64(1 + (candidateIndex*17+keyIndex*11)%113)
			if candidateIndex%2 == 1 && keyIndex%2 == 0 {
				state.maxFrequency[key] = uint64(1 + (candidateIndex*7+keyIndex*3)%19)
			}
		}
		states[candidateIndex] = state
	}

	const limit = 10
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
		limit, true, nil,
	)
	candidates := make([]joinOrderDPRankedState, len(states))
	for index, state := range states {
		candidates[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	want := referenceJoinOrderReservation(candidates, limit, true, nil)
	if len(got) != len(want) {
		t.Fatalf("retained count=%d, reference=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists || actual.rows != expected.rows || actual.work != expected.work ||
			actual.heuristic != expected.heuristic {
			t.Fatalf("mixed NDV/Histogram reservation mismatch for signature %q", signature)
		}
	}
}


func TestJoinOrderReservationPrecomputedRankedSignaturesMatchReference(t *testing.T) {
	const candidateCount = 40
	const keyCount = 10
	states := make([]joinOrderDPState, candidateCount)
	ranked := make([]joinOrderDPRankedState, candidateCount)
	for candidateIndex := range states {
		state := joinOrderDPState{
			rows: uint64(700 + candidateIndex*23),
			work: uint64(5 + (candidateIndex*2377)%70001),
			order: []int{candidateIndex % 17, (candidateIndex*9 + 1) % 17},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("ranked-key-%02d", keyIndex)
			state.distinct[key] = uint64(1 + (candidateIndex*19+keyIndex*5)%127)
			state.maxFrequency[key] = uint64(1 + (candidateIndex*11+keyIndex*7)%23)
		}
		states[candidateIndex] = state
		ranked[candidateIndex] = joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		}
	}
	const limit = 12
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: ranked}, limit, true, nil,
	)
	want := referenceJoinOrderReservation(ranked, limit, true, nil)
	if len(got) != len(want) {
		t.Fatalf("retained count=%d, reference=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists || actual.rows != expected.rows || actual.work != expected.work ||
			actual.heuristic != expected.heuristic {
			t.Fatalf("precomputed ranked reservation mismatch for signature %q", signature)
		}
	}
}


func TestJoinOrderReservationSharedWinnerIndexMembershipMatchesReference(t *testing.T) {
	const candidateCount = 24
	const keyCount = 24
	const winnerSpread = 6
	states := make([]joinOrderDPState, candidateCount)
	for candidateIndex := range states {
		rows := uint64(1000)
		if candidateIndex < winnerSpread {
			rows = 1_000_000_000
		}
		state := joinOrderDPState{
			rows: rows,
			work: uint64(1 + candidateIndex*97),
			order: []int{candidateIndex % 7, (candidateIndex*3 + 1) % 7},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("shared-winner-key-%02d", keyIndex)
			ndvWinner := keyIndex % winnerSpread
			skewWinner := ndvWinner
			if keyIndex%3 != 0 {
				skewWinner = (keyIndex + 1) % winnerSpread
			}
			ndv := uint64(10)
			if candidateIndex == ndvWinner {
				ndv = 1_000_000
			}
			frequency := uint64(1_000_000_000)
			if candidateIndex == skewWinner {
				frequency = 1
			}
			state.distinct[key] = ndv
			state.maxFrequency[key] = frequency
		}
		states[candidateIndex] = state
	}

	ranked := make([]joinOrderDPRankedState, len(states))
	for index, state := range states {
		ranked[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	const limit = 8
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
		limit, true, nil,
	)
	want := referenceJoinOrderReservation(ranked, limit, true, nil)
	if len(got) != len(want) {
		t.Fatalf("retained count=%d, reference=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists || actual.rows != expected.rows || actual.work != expected.work ||
			actual.heuristic != expected.heuristic {
			t.Fatalf("shared NDV/Skew winner membership mismatch for signature %q", signature)
		}
	}
}

func TestJoinOrderReservationInlineWinnerIndexesMatchReference(t *testing.T) {
	const candidateCount = 24
	const keyCount = 24
	const winnerSpread = 4
	states := make([]joinOrderDPState, candidateCount)
	for candidateIndex := range states {
		rows := uint64(1000)
		if candidateIndex < winnerSpread {
			rows = 1_000_000_000
		}
		state := joinOrderDPState{
			rows: rows,
			work: uint64(1 + candidateIndex*97),
			order: []int{candidateIndex % 7, (candidateIndex*3 + 1) % 7},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("shared-winner-key-%02d", keyIndex)
			ndvWinner := keyIndex % winnerSpread
			skewWinner := ndvWinner
			if keyIndex%3 != 0 {
				skewWinner = (keyIndex + 1) % winnerSpread
			}
			ndv := uint64(10)
			if candidateIndex == ndvWinner {
				ndv = 1_000_000
			}
			frequency := uint64(1_000_000_000)
			if candidateIndex == skewWinner {
				frequency = 1
			}
			state.distinct[key] = ndv
			state.maxFrequency[key] = frequency
		}
		states[candidateIndex] = state
	}

	ranked := make([]joinOrderDPRankedState, len(states))
	for index, state := range states {
		ranked[index] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
	}
	const limit = 8
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
		limit, true, nil,
	)
	want := referenceJoinOrderReservation(ranked, limit, true, nil)
	if len(got) != len(want) {
		t.Fatalf("retained count=%d, reference=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists || actual.rows != expected.rows || actual.work != expected.work ||
			actual.heuristic != expected.heuristic {
			t.Fatalf("shared NDV/Skew winner membership mismatch for signature %q", signature)
		}
	}
}

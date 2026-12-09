package runtime

import "testing"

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

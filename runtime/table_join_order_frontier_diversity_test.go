package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

func frontierDiversityFixture() []joinOrderDPRankedState {
	type candidate struct {
		name string
		work uint64
		rows uint64
		k1 uint64
		k2 uint64
	}
	items := []candidate{
		{name: "baseline", work: 1, rows: 100, k1: 10, k2: 10},
		{name: "cheap-2", work: 2, rows: 100, k1: 20, k2: 20},
		{name: "cheap-3", work: 3, rows: 100, k1: 30, k2: 30},
		{name: "cheap-4", work: 4, rows: 100, k1: 40, k2: 40},
		{name: "smallest", work: 100, rows: 1, k1: 1, k2: 1},
		{name: "max-k1", work: 90, rows: 90, k1: 100, k2: 2},
		{name: "max-k2", work: 80, rows: 80, k1: 2, k2: 100},
	}
	out := make([]joinOrderDPRankedState, len(items))
	for i, item := range items {
		out[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: item.work, rows: item.rows, order: []int{i, (i + 1) % len(items)},
				distinct: map[string]uint64{"customer_id": item.k1, "region_id": item.k2},
			},
			signature: item.name,
		}
	}
	return out
}

func TestJoinOrderFrontierDiversityReservesIndependentContinuationSignals(t *testing.T) {
	candidates := frontierDiversityFixture()
	const capacity = 4
	plain := retainJoinOrderDPFrontierRanked(candidates, capacity, true)
	diverse := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
	)
	if len(diverse) != capacity {
		t.Fatalf("diverse frontier size=%d, want %d", len(diverse), capacity)
	}
	for _, signature := range []string{"baseline", "smallest", "max-k1", "max-k2"} {
		if _, exists := diverse[signature]; !exists {
			t.Errorf("diversity frontier omitted protected continuation %q; plain Top-K=%v", signature, frontierSignatures(plain))
		}
	}
	if _, exists := plain["smallest"]; exists {
		t.Fatal("fixture error: smallest-row candidate unexpectedly fits plain Top-K")
	}
	if _, exists := plain["max-k1"]; exists {
		t.Fatal("fixture error: max-k1 candidate unexpectedly fits plain Top-K")
	}
}

func frontierSignatures(states map[string]joinOrderDPState) []string {
	signatures := make([]string, 0, len(states))
	for signature := range states {
		signatures = append(signatures, signature)
	}
	return signatures
}

func TestJoinOrderFrontierDiversityIsInvariantAcrossCandidatePermutations(t *testing.T) {
	candidates := frontierDiversityFixture()
	const capacity = 4
	want := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
	)
	random := rand.New(rand.NewSource(1231233))
	for permutation := 0; permutation < 64; permutation++ {
		shuffled := append([]joinOrderDPRankedState(nil), candidates...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: shuffled}, capacity, true, nil,
		)
		if len(got) != len(want) {
			t.Fatalf("permutation %d changed frontier size: got %d want %d", permutation, len(got), len(want))
		}
		for signature, expected := range want {
			actual, exists := got[signature]
			if !exists || actual.work != expected.work ||
				actual.rows != expected.rows ||
				compareJoinOrderRelationOrder(actual.order, expected.order) != 0 {
				t.Fatalf("permutation %d changed retained representative for %q", permutation, signature)
			}
		}
	}
}

func TestJoinOrderParetoPruningThenDiversityRetention(t *testing.T) {
	buckets := map[string]map[string]uint64{"customer_id": {"a": 4, "b": 2}}
	states := map[string]joinOrderDPState{
		"dominated": {
			work: 40, rows: 40,
			distinct: map[string]uint64{"customer_id": 10, "region_id": 5},
			maxFrequency: map[string]uint64{"customer_id": 8, "region_id": 4},
			valueFrequency: buckets,
		},
		"dominant": {
			work: 20, rows: 20,
			distinct: map[string]uint64{"customer_id": 20, "region_id": 10},
			maxFrequency: map[string]uint64{"customer_id": 4, "region_id": 2},
			valueFrequency: buckets,
		},
		"tradeoff": {
			work: 10, rows: 10,
			distinct: map[string]uint64{"customer_id": 5, "region_id": 20},
			maxFrequency: map[string]uint64{"customer_id": 2, "region_id": 1},
			valueFrequency: buckets,
		},
	}
	pruneJoinOrderDominatedStates(states)
	if _, exists := states["dominated"]; exists {
		t.Fatal("Pareto-dominated state survived pruning")
	}
	if _, exists := states["dominant"]; !exists {
		t.Fatal("Pareto-dominant state was removed")
	}
	if _, exists := states["tradeoff"]; !exists {
		t.Fatal("Pareto-incomparable continuation was removed")
	}

	candidates := make([]joinOrderDPRankedState, 0, len(states))
	for signature, state := range states {
		candidates = append(candidates, joinOrderDPRankedState{state: state, signature: signature})
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 8, false, nil,
	)
	if len(got) != len(states) {
		t.Fatalf("all-fit retention changed Pareto frontier size: got %d want %d", len(got), len(states))
	}
	for signature := range states {
		if _, exists := got[signature]; !exists {
			t.Errorf("all-fit retention lost Pareto state %q", signature)
		}
	}
	_ = fmt.Sprintf // keep diagnostic formatting available for future fixture extensions
}

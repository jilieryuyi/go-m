package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
)

// TestJoinOrderParetoDominanceLawsGenerated exercises the dominance relation
// as a partial order over independently generated statistical states. The
// dimensions deliberately include rows, work, per-key NDV, maximum frequency,
// exact value domains, feedback lineage, and accuracy lineage.
func TestJoinOrderParetoDominanceLawsGenerated(t *testing.T) {
	next := func(state *uint64) uint64 {
		*state = *state*2862933555777941757 + 3037000493
		return *state
	}
	states := make([]joinOrderDPState, 64)
	rng := uint64(0x5eed1284)
	for i := range states {
		states[i] = joinOrderDPState{
			rows: 1 + next(&rng)%1000,
			work: 1 + next(&rng)%5000,
			feedbackApplied: next(&rng)%3 == 0,
			heuristic: next(&rng)%4 == 0,
			distinct: map[string]uint64{
				"customer": 1 + next(&rng)%200,
				"region": 1 + next(&rng)%80,
				"product": 1 + next(&rng)%120,
			},
			maxFrequency: map[string]uint64{
				"customer": 1 + next(&rng)%40,
				"region": 1 + next(&rng)%20,
				"product": 1 + next(&rng)%30,
			},
			valueFrequency: map[string]map[string]uint64{
				"customer": {"c0": 7, "c1": 3},
				"region": {"north": 4, "south": 6},
			},
		}
	}

	for i := range states {
		if joinOrderDPStateDominates(states[i], states[i]) {
			t.Fatalf("state %d dominates itself", i)
		}
		for j := range states {
			if i == j { continue }
			if joinOrderDPStateDominates(states[i], states[j]) &&
				joinOrderDPStateDominates(states[j], states[i]) {
				t.Fatalf("dominance is not asymmetric for states %d and %d", i, j)
			}
		}
	}
	for i := range states {
		for j := range states {
			if !joinOrderDPStateDominates(states[i], states[j]) { continue }
			for k := range states {
				if joinOrderDPStateDominates(states[j], states[k]) &&
					!joinOrderDPStateDominates(states[i], states[k]) {
					t.Fatalf("dominance is not transitive: %d dominates %d, %d dominates %d, but first does not dominate third",
						i, j, j, k)
				}
			}
		}
	}
}

// TestPruneJoinOrderDominatedStatesGeneratedMatchesReference computes the
// expected frontier directly from the pairwise definition, then checks that
// pruning is independent of map insertion order for many generated batches.
func TestPruneJoinOrderDominatedStatesGeneratedMatchesReference(t *testing.T) {
	next := func(state *uint64) uint64 {
		*state = *state*6364136223846793005 + 1442695040888963407
		return *state
	}
	for seed := uint64(1); seed <= 80; seed++ {
		rng := seed
		count := 4 + int(next(&rng)%28)
		entries := make([]struct {
			key string
			state joinOrderDPState
		}, count)
		for i := range entries {
			entries[i].key = fmt.Sprintf("seed_%02d_state_%02d", seed, i)
			entries[i].state = joinOrderDPState{
				rows: 1 + next(&rng)%100,
				work: 1 + next(&rng)%500,
				feedbackApplied: next(&rng)%2 == 0,
				heuristic: next(&rng)%3 == 0,
				distinct: map[string]uint64{
					"k1": 1 + next(&rng)%30,
					"k2": 1 + next(&rng)%20,
				},
				maxFrequency: map[string]uint64{
					"k1": 1 + next(&rng)%15,
					"k2": 1 + next(&rng)%10,
				},
				valueFrequency: map[string]map[string]uint64{
					"k1": {"a": 5, "b": 5},
				},
			}
		}

		want := make(map[string]struct{}, count)
		for i, candidate := range entries {
			dominated := false
			for j, other := range entries {
				if i != j && joinOrderDPStateDominates(other.state, candidate.state) {
					dominated = true
					break
				}
			}
			if !dominated { want[candidate.key] = struct{}{} }
		}

		permutation := make([]int, count)
		for i := range permutation { permutation[i] = i }
		for i := count-1; i > 0; i-- {
			j := int(next(&rng) % uint64(i+1))
			permutation[i], permutation[j] = permutation[j], permutation[i]
		}
		got := make(map[string]joinOrderDPState, count)
		for _, index := range permutation {
			got[entries[index].key] = entries[index].state
		}
		pruneJoinOrderDominatedStates(got)
		gotKeys := make([]string, 0, len(got))
		for key := range got { gotKeys = append(gotKeys, key) }
		sort.Strings(gotKeys)
		wantKeys := make([]string, 0, len(want))
		for key := range want { wantKeys = append(wantKeys, key) }
		sort.Strings(wantKeys)
		if !reflect.DeepEqual(gotKeys, wantKeys) {
			t.Fatalf("seed=%d: pruned frontier differs from reference: got=%v want=%v",
				seed, gotKeys, wantKeys)
		}
	}
}

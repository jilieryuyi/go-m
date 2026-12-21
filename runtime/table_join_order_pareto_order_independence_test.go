package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestJoinOrderParetoStrategiesAreIndependentOfConstructionOrder(t *testing.T) {
	next := func(seed *uint64) uint64 {
		*seed = *seed*6364136223846793005 + 1442695040888963407
		return *seed
	}
	strategies := []struct {
		name string
		prune func(map[string]joinOrderDPState)
	}{
		{name: "pairwise", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesPairwise(states, nil)
		}},
		{name: "incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncremental(states, nil)
		}},
		{name: "partitioned_incremental", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesIncrementalPartitioned(states, nil)
		}},
		{name: "measured_batch", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesMeasured(states, nil)
		}},
		{name: "adaptive", prune: func(states map[string]joinOrderDPState) {
			pruneJoinOrderDominatedStatesAdaptive(states, nil)
		}},
	}

	for seed := uint64(1); seed <= 100; seed++ {
		rng := seed * 0x9e3779b97f4a7c15
		count := 8 + int(next(&rng)%49)
		entries := make([]struct {
			key string
			state joinOrderDPState
		}, count)
		for i := range entries {
			distinct := make(map[string]uint64)
			maxFrequency := make(map[string]uint64)
			for key := 0; key < 7; key++ {
				if next(&rng)%3 == 0 {
					distinct[fmt.Sprintf("d%d", key)] = next(&rng)%9
				}
				if next(&rng)%3 == 0 {
					maxFrequency[fmt.Sprintf("f%d", key)] = next(&rng)%9
				}
			}
			if next(&rng)%5 == 0 {
				distinct = nil
			}
			if next(&rng)%5 == 0 {
				maxFrequency = nil
			}
			histograms := make(map[string]map[string]uint64)
			for h := 0; h < int(next(&rng)%5); h++ {
				buckets := make(map[string]uint64)
				for b := 0; b < int(next(&rng)%5); b++ {
					buckets[fmt.Sprintf("v%d", b)] = next(&rng)%7
				}
				histograms[fmt.Sprintf("h%d", h)] = buckets
			}
			switch next(&rng)%4 {
			case 0:
				histograms = nil
			case 1:
				histograms = map[string]map[string]uint64{}
			}
			entries[i].key = fmt.Sprintf("seed_%03d_state_%03d", seed, i)
			entries[i].state = joinOrderDPState{
				rows: next(&rng)%30,
				work: next(&rng)%30,
				feedbackApplied: next(&rng)%2 == 0,
				heuristic: next(&rng)%3 == 0,
				distinct: distinct,
				maxFrequency: maxFrequency,
				valueFrequency: histograms,
			}
			// Equal complete states make strict-dominance boundaries explicit.
			if i > 0 && i%9 == 0 {
				entries[i].state = entries[i-1].state
			}
		}

		var expected []string
		for permutation := 0; permutation < 4; permutation++ {
			order := make([]int, count)
			for i := range order {
				order[i] = i
			}
			for i := count - 1; i > 0; i-- {
				j := int(next(&rng) % uint64(i+1))
				order[i], order[j] = order[j], order[i]
			}
			input := make(map[string]joinOrderDPState, count)
			for _, index := range order {
				input[entries[index].key] = entries[index].state
			}

			reference := cloneJoinOrderParetoTestStates(input)
			pruneJoinOrderDominatedStatesPairwise(reference, nil)
			want := joinOrderParetoTestSignatures(reference)
			if permutation == 0 {
				expected = want
			} else if !reflect.DeepEqual(want, expected) {
				t.Fatalf("seed=%d permutation=%d: pairwise reference changed with construction order: got=%v want=%v",
					seed, permutation, want, expected)
			}

			for _, strategy := range strategies[1:] {
				got := cloneJoinOrderParetoTestStates(input)
				strategy.prune(got)
				if actual := joinOrderParetoTestSignatures(got); !reflect.DeepEqual(actual, want) {
					t.Fatalf("seed=%d permutation=%d strategy=%s: frontier mismatch: got=%v want=%v",
						seed, permutation, strategy.name, actual, want)
				}
			}
		}
	}
}

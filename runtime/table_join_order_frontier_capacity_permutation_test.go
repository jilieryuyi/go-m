package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestJoinOrderFrontierCapacityIsInvariantAcrossCandidatePermutations(t *testing.T) {
	const candidateCount = 768
	const uniqueStates = 192
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for i := range candidates {
		stateID := (i * 73) % uniqueStates
		feedback := stateID%4 == 0
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				rows: uint64(stateID + 1),
				work: uint64((i*1877 + stateID*41) % 50000),
				order: []int{(stateID + i/uniqueStates) % 12, (stateID*5 + i/uniqueStates) % 12},
				distinct: map[string]uint64{"key": uint64(stateID%53 + 1)},
				feedbackApplied: feedback,
			},
			signature: fmt.Sprintf("perm-state-%03d-feedback-%t", stateID, feedback),
		}
	}

	limits := []int{16, 32, 64, 128, 256}
	baselines := make(map[int]map[string]joinOrderDPState, len(limits))
	for _, limit := range limits {
		baselines[limit] = retainJoinOrderDPFrontierRanked(candidates, limit, true)
	}
	random := rand.New(rand.NewSource(1231231))
	for permutation := 0; permutation < 24; permutation++ {
		shuffled := append([]joinOrderDPRankedState(nil), candidates...)
		random.Shuffle(len(shuffled), func(i, j int) {
			shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
		})
		for _, limit := range limits {
			got := retainJoinOrderDPFrontierRanked(shuffled, limit, true)
			if !reflect.DeepEqual(got, baselines[limit]) {
				t.Fatalf("candidate permutation %d changed retained frontier at K=%d", permutation, limit)
			}
		}
	}
}

package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// Exercise both sides of the bounded signature-cache threshold with
// randomized candidate order, repeated logical states, and map insertion
// order variation. Cached and uncached retention must select identical
// representatives, including the second cardinality-reservation pass.
func TestJoinOrderFrontierSignatureCacheRandomizedDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(1696))
	const limit = 12

	for iteration := 0; iteration < 80; iteration++ {
		candidateCount := limit + 1 + rng.Intn(limit*3)
		states := make([]joinOrderDPState, candidateCount)
		for index := range states {
			// Reuse a prior state's planning identity in a subset of cases,
			// but vary rank fields so duplicate replacement is exercised.
			if index > 0 && rng.Intn(5) == 0 {
				duplicate := states[rng.Intn(index)]
				duplicate.work = uint64(1 + rng.Intn(100000))
				duplicate.order = []int{rng.Intn(17), rng.Intn(17)}
				states[index] = duplicate
				continue
			}

			keyOrder := rng.Perm(7)
			distinct := make(map[string]uint64, 7)
			maxFrequency := make(map[string]uint64, 7)
			for _, keyIndex := range keyOrder {
				key := fmt.Sprintf("key-%02d", keyIndex)
				distinct[key] = uint64(1 + rng.Intn(1000))
				maxFrequency[key] = uint64(1 + rng.Intn(100))
			}
			valueFrequency := make(map[string]map[string]uint64, 3)
			for distribution := 0; distribution < 3; distribution++ {
				values := make(map[string]uint64, 1+rng.Intn(6))
				for _, valueIndex := range rng.Perm(8)[:1+rng.Intn(6)] {
					values[fmt.Sprintf("value-%02d", valueIndex)] = uint64(1 + rng.Intn(500))
				}
				valueFrequency[fmt.Sprintf("distribution-%d", distribution)] = values
			}
			states[index] = joinOrderDPState{
				rows: uint64(100 + rng.Intn(100000)),
				work: uint64(1 + rng.Intn(100000)),
				order: []int{rng.Intn(17), rng.Intn(17), rng.Intn(17)},
				heuristic: rng.Intn(2) == 0,
				feedbackApplied: rng.Intn(2) == 0,
				confidenceLineage: uint16(rng.Intn(4)),
				evidenceLineage: uint64(rng.Intn(32)),
				coverageLineage: fmt.Sprintf("coverage-%d", rng.Intn(5)),
				distinct: distinct,
				maxFrequency: maxFrequency,
				valueFrequency: valueFrequency,
			}
		}
		rng.Shuffle(len(states), func(i, j int) {
			states[i], states[j] = states[j], states[i]
		})

		cachedSource := joinOrderFrontierCandidateSource{
			states: states,
			workspace: new(joinOrderSignatureWorkspace),
		}
		cachedSource.prepareSignatureCache()
		cached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			cachedSource, limit, true, nil,
		)
		for index, signature := range cachedSource.signatureCache {
			if signature == "" {
				t.Fatalf("iteration %d: candidate %d was not memoized", iteration, index)
			}
		}

		uncached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			},
			limit, true, nil,
		)

		ranked := make([]joinOrderDPRankedState, len(states))
		for index, state := range states {
			ranked[index] = joinOrderDPRankedState{
				state: state,
				signature: joinOrderStateSignature(state),
			}
		}
		reference := referenceJoinOrderReservation(ranked, limit, true, nil)

		if !reflect.DeepEqual(cached, uncached) {
			t.Fatalf("iteration %d: cached and uncached frontiers differ", iteration)
		}
		if !reflect.DeepEqual(cached, reference) {
			t.Fatalf("iteration %d: cached frontier differs from ranked reference", iteration)
		}
	}
}

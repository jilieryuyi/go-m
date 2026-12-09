package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// TestJoinOrderFrontierSignatureCachePolicyRandomizedReference exercises both
// sides of the bounded-cache policy transition through the real reservation
// entry point. The independent oracle receives freshly encoded ranked states,
// so cache selection cannot influence the expected representatives.
func TestJoinOrderFrontierSignatureCachePolicyRandomizedReference(t *testing.T) {
	const seed int64 = 1713
	rng := rand.New(rand.NewSource(seed))
	for _, limit := range []int{4, 8, 16, 32} {
		for _, candidateCount := range []int{limit, limit + 1, 2 * limit, 2*limit + 1, 3 * limit} {
			for scenario := 0; scenario < 12; scenario++ {
				states := make([]joinOrderDPState, candidateCount)
				for index := range states {
					state := joinOrderDPState{
						rows: uint64(1 + rng.Intn(1_000_000)),
						work: uint64(1 + rng.Intn(100_000)),
						heuristic: rng.Intn(5) == 0,
						confidenceLineage: uint64(rng.Intn(32)),
						evidenceLineage: uint64(rng.Intn(64)),
						coverageLineage: fmt.Sprintf("coverage-%d", rng.Intn(9)),
						feedbackApplied: rng.Intn(2) == 0,
						order: []int{rng.Intn(19), rng.Intn(19), rng.Intn(19)},
					}
					if rng.Intn(7) != 0 {
						state.distinct = make(map[string]uint64)
						state.maxFrequency = make(map[string]uint64)
						for keyIndex := 0; keyIndex < 1+rng.Intn(7); keyIndex++ {
							key := fmt.Sprintf("key-%02d", rng.Intn(11))
							state.distinct[key] = uint64(1 + rng.Intn(500))
							if rng.Intn(3) != 0 {
								state.maxFrequency[key] = uint64(1 + rng.Intn(100))
							}
						}
					}
					if rng.Intn(4) == 0 {
						state.valueFrequency = map[string]map[string]uint64{
							"customer": {
								"north": uint64(rng.Intn(100)),
								"south": uint64(rng.Intn(100)),
							},
						}
					}
					// Inject exact duplicates and near-duplicates so the
					// reservation path must preserve canonical representatives.
					if index > 0 && rng.Intn(9) == 0 {
						state = states[rng.Intn(index)]
					}
					states[index] = state
				}

				ranked := make([]joinOrderDPRankedState, len(states))
				for index, state := range states {
					ranked[index] = joinOrderDPRankedState{
						state: state,
						signature: joinOrderStateSignature(state),
					}
				}
				reserveBaseline := scenario%2 == 0
				want := referenceJoinOrderReservation(ranked, limit, reserveBaseline, nil)
				workspace := new(joinOrderSignatureWorkspace)
				got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states, workspace: workspace},
					limit, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("seed=%d limit=%d candidates=%d scenario=%d baseline=%t: cached-policy result differs from reference",
						seed, limit, candidateCount, scenario, reserveBaseline)
				}
				withoutWorkspace := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states},
					limit, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(withoutWorkspace, want) {
					t.Fatalf("seed=%d limit=%d candidates=%d scenario=%d baseline=%t: workspace-free result differs from reference",
						seed, limit, candidateCount, scenario, reserveBaseline)
				}
			}
		}
	}
}

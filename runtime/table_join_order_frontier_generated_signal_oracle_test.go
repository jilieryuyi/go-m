package runtime

import (
	"fmt"
	"math/bits"
	"math/rand"
	"testing"
)

// TestJoinOrderFrontierGeneratedSignalAllocationAgainstOracle broadens the
// hand-built signal fixture into deterministic generated workloads. The
// exhaustive oracle defines the best attainable coverage at each capacity;
// production retention must not claim more coverage or a lower work sum than
// that optimum.
func TestJoinOrderFrontierGeneratedSignalAllocationAgainstOracle(t *testing.T) {
	random := rand.New(rand.NewSource(1516))
	for scenario := 0; scenario < 48; scenario++ {
		candidateCount := 9 + random.Intn(5)
		candidates := make([]joinOrderDPRankedState, candidateCount)
		for i := range candidates {
			rows := uint64(100 + random.Intn(9000))
			customerNDV := uint64(1 + random.Intn(300))
			regionNDV := uint64(1 + random.Intn(300))
			customerMax := uint64(1 + random.Intn(int(rows)))
			regionMax := uint64(1 + random.Intn(int(rows)))
			candidates[i] = joinOrderDPRankedState{
				signature: fmt.Sprintf("generated-%02d-%02d", scenario, i),
				state: joinOrderDPState{
					work: uint64(1 + random.Intn(100000)),
					rows: rows,
					order: []int{i % candidateCount, (i + 1) % candidateCount},
					distinct: map[string]uint64{
						"customer_id": customerNDV,
						"region_id": regionNDV,
					},
					maxFrequency: map[string]uint64{
						"customer_id": customerMax,
						"region_id": regionMax,
					},
					feedbackApplied: i != 0,
				},
			}
		}
		candidates[0].signature = "baseline"
		candidates[0].state.feedbackApplied = false

		signalOracle := buildJoinFrontierSignalOracle(candidates)
		for _, capacity := range []int{2, 3, 4, 6, 8} {
			if capacity >= candidateCount {
				continue
			}
			t.Run(fmt.Sprintf("scenario_%02d/K_%02d", scenario, capacity), func(t *testing.T) {
				actual := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
				)
				if len(actual) != capacity {
					t.Fatalf("retained %d candidates at capacity %d", len(actual), capacity)
				}
				if _, ok := actual[candidates[0].signature]; !ok {
					t.Fatal("required baseline candidate was not retained")
				}

				var actualMask uint64
				var actualWork uint64
				for signature, state := range actual {
					actualMask |= signalOracle.maskBySignature[signature]
					actualWork += state.work
				}
				oracleSet, oracleMask := exhaustiveJoinFrontierSignalSelection(
					candidates, capacity, signalOracle,
				)
				oracleWork := uint64(0)
				for _, signature := range oracleSet {
					for _, candidate := range candidates {
						if candidate.signature == signature {
							oracleWork += candidate.state.work
							break
						}
					}
				}
				actualCoverage := bits.OnesCount64(actualMask)
				oracleCoverage := bits.OnesCount64(oracleMask)
				if actualCoverage > oracleCoverage {
					t.Fatalf("production coverage %d exceeds exhaustive optimum %d",
						actualCoverage, oracleCoverage)
				}
				if actualCoverage == oracleCoverage && actualWork < oracleWork {
					t.Fatalf("production work %d is below exhaustive optimum %d at equal coverage",
						actualWork, oracleWork)
				}

				permuted := append([]joinOrderDPRankedState(nil), candidates...)
				randomPermutation := rand.New(rand.NewSource(int64(scenario*100 + capacity)))
				randomPermutation.Shuffle(len(permuted), func(i, j int) {
					permuted[i], permuted[j] = permuted[j], permuted[i]
				})
				reordered := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: permuted}, capacity, true, nil,
				)
				if len(reordered) != len(actual) {
					t.Fatalf("candidate permutation changed frontier size: %d != %d", len(reordered), len(actual))
				}
				for signature, expected := range actual {
					got, exists := reordered[signature]
					if !exists || got.work != expected.work ||
						got.rows != expected.rows ||
						compareJoinOrderRelationOrder(got.order, expected.order) != 0 {
						t.Fatalf("candidate permutation changed retained representative %q", signature)
					}
				}
				t.Logf("coverage=%d/%d oracle=%d/%d coverage_regret=%d work=%d oracle_work=%d",
					actualCoverage, len(signalOracle.names), oracleCoverage, len(signalOracle.names),
					oracleCoverage-actualCoverage, actualWork, oracleWork)
			})
		}
	}
}

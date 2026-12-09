package runtime

import (
	"fmt"
	"math/bits"
	"math/rand"
	"testing"
)

// BenchmarkJoinOrderFrontierGeneratedSignalRegret measures the current
// retention heuristic against the exhaustive signal oracle on reproducible,
// statistically varied candidate sets. Oracle construction is outside the
// timed region; the timed operation is the production retention decision.
func BenchmarkJoinOrderFrontierGeneratedSignalRegret(b *testing.B) {
	for _, candidateCount := range []int{10, 12, 14} {
		for _, capacity := range []int{2, 4, 6, 8} {
			if capacity >= candidateCount {
				continue
			}
			b.Run(fmt.Sprintf("candidates_%02d/K_%02d", candidateCount, capacity), func(b *testing.B) {
				random := rand.New(rand.NewSource(int64(1517 + candidateCount*100 + capacity)))
				candidates := make([]joinOrderDPRankedState, candidateCount)
				for i := range candidates {
					rows := uint64(100 + random.Intn(9000))
					candidates[i] = joinOrderDPRankedState{
						signature: fmt.Sprintf("bench-%02d", i),
						state: joinOrderDPState{
							work: uint64(1 + random.Intn(100000)),
							rows: rows,
							order: []int{i, (i + 1) % candidateCount},
							distinct: map[string]uint64{
								"customer_id": uint64(1 + random.Intn(300)),
								"region_id": uint64(1 + random.Intn(300)),
							},
							maxFrequency: map[string]uint64{
								"customer_id": uint64(1 + random.Intn(int(rows))),
								"region_id": uint64(1 + random.Intn(int(rows))),
							},
							feedbackApplied: i != 0,
						},
					}
				}
				candidates[0].signature = "baseline"
				candidates[0].state.feedbackApplied = false

				oracle := buildJoinFrontierSignalOracle(candidates)
				oracleSet, oracleMask := exhaustiveJoinFrontierSignalSelection(candidates, capacity, oracle)
				oracleWork := uint64(0)
				for _, signature := range oracleSet {
					for _, candidate := range candidates {
						if candidate.signature == signature {
							oracleWork += candidate.state.work
							break
						}
					}
				}
				actual := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
				)
				var actualMask uint64
				var actualWork uint64
				for signature, state := range actual {
					actualMask |= oracle.maskBySignature[signature]
					actualWork += state.work
				}
				coverageRegret := bits.OnesCount64(oracleMask) - bits.OnesCount64(actualMask)
				workRegret := int64(actualWork) - int64(oracleWork)

				b.ReportAllocs()
				b.ReportMetric(float64(coverageRegret), "coverage_regret/op")
				b.ReportMetric(float64(workRegret), "work_regret/op")
				b.ReportMetric(float64(bits.OnesCount64(actualMask)), "signals_retained/op")
				b.ReportMetric(float64(oracleSetCount(oracleSet)), "oracle_candidates/op")
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
					)
				}
			})
		}
	}
}

func oracleSetCount(signatures []string) int {
	return len(signatures)
}

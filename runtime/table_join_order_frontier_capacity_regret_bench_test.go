package runtime

import (
	"fmt"
	"testing"
)

// BenchmarkOptimizeInnerJoinOrderFrontierCapacityRegret measures the complete
// optimizer under explicit frontier ceilings. The exhaustive oracle is built
// before the timer starts; each sub-benchmark reports the selected plan's
// regret, peak candidate count, and capacity-limited events alongside normal
// ns/op and allocation metrics.
func BenchmarkOptimizeInnerJoinOrderFrontierCapacityRegret(b *testing.B) {
	for _, relationCount := range []int{6, 8} {
		for _, dense := range []bool{false, true} {
			relations, predicates := makeJoinOrderBenchmarkInput(relationCount, dense)
			oracle, _, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
			if len(oracle.order) != relationCount {
				b.Fatalf("oracle returned incomplete plan for relations=%d dense=%t", relationCount, dense)
			}
			topology := "sparse"
			if dense {
				topology = "dense"
			}
			for _, capacity := range []int{0, 16, 32, 64, 128} {
				name := fmt.Sprintf("relations_%02d/%s/capacity_%03d", relationCount, topology, capacity)
				b.Run(name, func(b *testing.B) {
					var regret uint64
					var peakCandidates, limitedEvents int
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						diagnostics := new(joinOrderFrontierDiagnostics)
						plan, err := optimizeInnerJoinOrderWithFrontierDiagnostics(
							relations, predicates, nil, capacity, diagnostics,
						)
						if err != nil {
							b.Fatal(err)
						}
						if len(plan.RelationOrder) != relationCount {
							b.Fatalf("incomplete plan: %v", plan.RelationOrder)
						}
						if plan.EstimatedWork < oracle.work {
							b.Fatalf("optimizer work %d below oracle %d", plan.EstimatedWork, oracle.work)
						}
						regret = plan.EstimatedWork - oracle.work
						peakCandidates = diagnostics.PeakCandidates
						limitedEvents = diagnostics.CapacityLimitedEvents
					}
					b.ReportMetric(float64(regret), "regret/op")
					b.ReportMetric(float64(peakCandidates), "peak_candidates/op")
					b.ReportMetric(float64(limitedEvents), "capacity_limited/op")
				})
			}
		}
	}
}

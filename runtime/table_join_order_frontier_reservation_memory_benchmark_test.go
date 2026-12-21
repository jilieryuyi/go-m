package runtime

import (
	"fmt"
	goruntime "runtime"
	"testing"
)

var joinOrderReservationMemoryBenchmarkSink map[string]joinOrderDPState

func joinOrderReservationMemoryStates(candidateCount, keyCount, histogramPercent, overlapPercent int) []joinOrderDPState {
	histogramStart := candidateCount * (100 - histogramPercent) / 100
	return joinOrderReservationMixedEvidenceStates(candidateCount, keyCount, histogramStart, overlapPercent)
}

// BenchmarkJoinOrderReservationPromotionMemory measures the complete
// production collector's allocation footprint for mixed NDV/histogram sources.
// The fixture is allocated before timing; the returned frontier is retained
// globally so the compiler cannot discard it.
func BenchmarkJoinOrderReservationPromotionMemory(b *testing.B) {
	for _, candidateCount := range []int{1000, 10000, 25000} {
		for _, keyCount := range []int{8, 32} {
			for _, histogramPercent := range []int{25, 75} {
				for _, overlapPercent := range []int{0, 50, 100} {
					states := joinOrderReservationMemoryStates(candidateCount, keyCount, histogramPercent, overlapPercent)
					for _, workspaceMode := range []string{"reused", "none"} {
						name := fmt.Sprintf("candidates_%05d/keys_%02d/histogram_%02d%%/overlap_%03d%%/%s",
							candidateCount, keyCount, histogramPercent, overlapPercent, workspaceMode)
						b.Run(name, func(b *testing.B) {
							source := joinOrderFrontierCandidateSource{states: states}
							if workspaceMode == "reused" {
								source.workspace = new(joinOrderSignatureWorkspace)
							}
							b.ReportAllocs()
							b.ReportMetric(float64(candidateCount), "candidates/op")
							b.ResetTimer()
							for iteration := 0; iteration < b.N; iteration++ {
								joinOrderReservationMemoryBenchmarkSink =
									retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
										source, 64, true, nil,
									)
							}
						})
					}
				}
			}
		}
	}
}

// BenchmarkJoinOrderReservationPromotionGCLifecycle contrasts natural GC
// scheduling with periodic forced collection. GC calls are outside the timed
// region; the benchmark reports their count separately so allocation throughput
// and collection frequency can be evaluated independently.
func BenchmarkJoinOrderReservationPromotionGCLifecycle(b *testing.B) {
	for _, candidateCount := range []int{1000, 10000} {
		states := joinOrderReservationMemoryStates(candidateCount, 32, 50, 50)
		for _, gcEvery := range []int{0, 16} {
			name := fmt.Sprintf("candidates_%05d/gc_every_%02d", candidateCount, gcEvery)
			b.Run(name, func(b *testing.B) {
				source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
				gcCount := 0
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					joinOrderReservationMemoryBenchmarkSink =
						retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, 64, true, nil,
						)
					if gcEvery != 0 && (iteration+1)%gcEvery == 0 {
						b.StopTimer()
						goruntime.GC()
						gcCount++
						b.StartTimer()
					}
				}
				b.ReportMetric(float64(gcCount), "forced-GC")
			})
		}
	}
}

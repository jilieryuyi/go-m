package runtime

import (
	"fmt"
	"strconv"
	"testing"
	"time"
)

func benchmarkRetainedJoinFeedback(samples int) []JoinExecutionFeedback {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	feedback := make([]JoinExecutionFeedback, samples)
	for i := range feedback {
		feedback[i] = JoinExecutionFeedback{
			PlanID: "benchmark-plan",
			ExecutionID: strconv.Itoa(i),
			ObservedAt: now.Add(-time.Duration(samples-i) * time.Second),
			ActualRowsAfterStep: []uint64{
				uint64(1000 + i%97),
				uint64(500 + i%53),
				uint64(200 + i%29),
				uint64(80 + i%17),
			},
		}
	}
	return feedback
}

// BenchmarkRetainJoinExecutionFeedback measures sorting, cloning, and bounded
// window selection across increasing historical sample counts.
func BenchmarkRetainJoinExecutionFeedback(b *testing.B) {
	for _, sampleCount := range []int{16, 256, 1024} {
		b.Run(fmt.Sprintf("samples-%d", sampleCount), func(b *testing.B) {
			samples := benchmarkRetainedJoinFeedback(sampleCount)
			policy := JoinExecutionFeedbackRetentionPolicy{
				Now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
				MaxAge: 24 * time.Hour,
				MaxSamples: sampleCount / 2,
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := RetainJoinExecutionFeedback("benchmark-plan", samples, policy); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkCalibrateRetainedJoinExecutionFeedback measures the complete
// bounded-history path, including retention and per-stage calibration.
func BenchmarkCalibrateRetainedJoinExecutionFeedback(b *testing.B) {
	for _, sampleCount := range []int{16, 256, 1024} {
		b.Run(fmt.Sprintf("samples-%d", sampleCount), func(b *testing.B) {
			samples := benchmarkRetainedJoinFeedback(sampleCount)
			policy := JoinExecutionFeedbackRetentionPolicy{
				Now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
				MaxAge: 24 * time.Hour,
				MaxSamples: sampleCount / 2,
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := CalibrateRetainedJoinExecutionFeedback("benchmark-plan", samples, policy); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

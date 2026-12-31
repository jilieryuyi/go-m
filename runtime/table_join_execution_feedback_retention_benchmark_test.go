package runtime

import (
	"sync/atomic"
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


// BenchmarkJoinExecutionFeedbackStoreRetainAndCalibrate measures the store
// path after its initial capacity trim. The timed iterations therefore measure
// steady-state retention, snapshot replacement, and calibration at a bounded
// retained-window size rather than repeatedly paying fixture setup costs.
func BenchmarkJoinExecutionFeedbackStoreRetainAndCalibrate(b *testing.B) {
	for _, retainedCount := range []int{8, 128, 512} {
		b.Run(fmt.Sprintf("retained-%d", retainedCount), func(b *testing.B) {
			now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			var store JoinExecutionFeedbackStore
			initial := benchmarkRetainedJoinFeedback(retainedCount * 2)
			if _, err := store.AddBatch(initial); err != nil {
				b.Fatal(err)
			}
			policy := JoinExecutionFeedbackRetentionPolicy{
				Now: now,
				MaxAge: 24 * time.Hour,
				MaxSamples: retainedCount,
			}
			if _, _, err := store.RetainAndCalibrate("benchmark-plan", policy); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := store.RetainAndCalibrate("benchmark-plan", policy); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkJoinExecutionFeedbackStoreMixedParallel measures write-lock
// contention under a mixed workload: seven insertion operations for every
// retention-and-calibration operation. All workers share one plan to exercise
// the same lock and map partition used by a busy optimizer workload.
func BenchmarkJoinExecutionFeedbackStoreMixedParallel(b *testing.B) {
	const planID = "benchmark-plan"
	const maxSamples = 1024
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var store JoinExecutionFeedbackStore
	if _, err := store.AddBatch(benchmarkRetainedJoinFeedback(maxSamples)); err != nil {
		b.Fatal(err)
	}
	policy := JoinExecutionFeedbackRetentionPolicy{
		Now: now,
		MaxAge: 24 * time.Hour,
		MaxSamples: maxSamples,
	}
	var sequence atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			id := sequence.Add(1)
			if id%8 == 0 {
				if _, _, err := store.RetainAndCalibrate(planID, policy); err != nil {
					b.Error(err)
					return
				}
				continue
			}
			feedback := JoinExecutionFeedback{
				PlanID: planID,
				ExecutionID: strconv.FormatUint(id+1_000_000, 10),
				ObservedAt: now,
				ActualRowsAfterStep: []uint64{1000 + id%97, 500 + id%53, 200 + id%29, 80 + id%17},
			}
			if _, err := store.Add(feedback); err != nil {
				b.Error(err)
				return
			}
		}
	})
}


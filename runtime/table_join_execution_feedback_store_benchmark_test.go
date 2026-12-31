package runtime

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
)

func BenchmarkJoinExecutionFeedbackStoreAdd(b *testing.B) {
	var store JoinExecutionFeedbackStore
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		feedback := JoinExecutionFeedback{
			PlanID: "benchmark-plan",
			ExecutionID: strconv.Itoa(i),
			ActualRowsAfterStep: []uint64{100, 50, 25, 10},
		}
		if _, err := store.Add(feedback); err != nil { b.Fatal(err) }
	}
}

func BenchmarkJoinExecutionFeedbackStoreAddBatch(b *testing.B) {
	const batchSize = 16
	var store JoinExecutionFeedbackStore
	batch := make([]JoinExecutionFeedback, batchSize)
	var sequence uint64
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		base := atomic.AddUint64(&sequence, batchSize)
		for j := range batch {
			batch[j] = JoinExecutionFeedback{
				PlanID: "benchmark-plan",
				ExecutionID: fmt.Sprintf("%d", base+uint64(j)),
				ActualRowsAfterStep: []uint64{100, 50, 25, 10},
			}
		}
		if _, err := store.AddBatch(batch); err != nil { b.Fatal(err) }
	}
}

func BenchmarkJoinExecutionFeedbackStoreSnapshot(b *testing.B) {
	var store JoinExecutionFeedbackStore
	batch := make([]JoinExecutionFeedback, 256)
	for i := range batch {
		batch[i] = JoinExecutionFeedback{
			PlanID: "benchmark-plan",
			ExecutionID: strconv.Itoa(i),
			ActualRowsAfterStep: []uint64{100, 50, 25, 10},
		}
	}
	if _, err := store.AddBatch(batch); err != nil { b.Fatal(err) }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := store.Snapshot("benchmark-plan"); err != nil { b.Fatal(err) }
	}
}

func BenchmarkJoinExecutionFeedbackStoreParallelAdd(b *testing.B) {
	var store JoinExecutionFeedbackStore
	var sequence uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			id := atomic.AddUint64(&sequence, 1)
			feedback := JoinExecutionFeedback{
				PlanID: "benchmark-plan",
				ExecutionID: strconv.FormatUint(id, 10),
				ActualRowsAfterStep: []uint64{100, 50, 25, 10},
			}
			if _, err := store.Add(feedback); err != nil { b.Error(err); return }
		}
	})
}

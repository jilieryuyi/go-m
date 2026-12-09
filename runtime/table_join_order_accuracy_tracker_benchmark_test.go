package runtime

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
)

func accuracyBenchmarkFixture(b *testing.B) ([]JoinOrderRelation, []JoinOrderPredicate, JoinOrderPlan, string) {
	b.Helper()
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 100000, DistinctKeys: map[string]uint64{"a": 1000}},
		{Name: "B", Rows: 80000, DistinctKeys: map[string]uint64{"b": 800}},
		{Name: "C", Rows: 60000, DistinctKeys: map[string]uint64{"c": 600}},
		{Name: "D", Rows: 40000, DistinctKeys: map[string]uint64{"d": 400}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "b", RightKey: "c"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "c", RightKey: "d"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		b.Fatal(err)
	}
	return relations, predicates, plan, "accuracy-benchmark-plan"
}

func BenchmarkJoinOrderAccuracyTrackerObserve(b *testing.B) {
	relations, predicates, plan, planID := accuracyBenchmarkFixture(b)
	tracker, err := NewJoinOrderAccuracyTracker(1024)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		feedback, err := NewJoinExecutionFeedbackForExecution(
			planID, "observe-"+strconv.Itoa(i), plan.EstimatedRowsAfterStep,
		)
		if err != nil {
			b.Fatal(err)
		}
		if err := tracker.Observe(planID, relations, predicates, plan, feedback); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJoinOrderAccuracyTrackerSnapshot(b *testing.B) {
	relations, predicates, plan, planID := accuracyBenchmarkFixture(b)
	tracker, err := NewJoinOrderAccuracyTracker(1024)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 1024; i++ {
		feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
			planID, "snapshot-"+strconv.Itoa(i), plan.EstimatedRowsAfterStep,
		)
		if feedbackErr != nil {
			b.Fatal(feedbackErr)
		}
		if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
			b.Fatal(observeErr)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = tracker.Snapshot()
	}
}

func BenchmarkJoinOrderAccuracyTrackerObserveParallel(b *testing.B) {
	relations, predicates, plan, planID := accuracyBenchmarkFixture(b)
	tracker, err := NewJoinOrderAccuracyTracker(1024)
	if err != nil {
		b.Fatal(err)
	}
	var sequence atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			id := fmt.Sprintf("parallel-%d", sequence.Add(1))
			feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
				planID, id, plan.EstimatedRowsAfterStep,
			)
			if feedbackErr != nil {
				b.Error(feedbackErr)
				continue
			}
			if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
				b.Error(observeErr)
			}
		}
	})
}


// BenchmarkJoinOrderAccuracyTrackerObserveFullWindow measures the steady-state
// path after every stage sample ring and the execution-ID FIFO reach capacity.
func BenchmarkJoinOrderAccuracyTrackerObserveFullWindow(b *testing.B) {
	relations, predicates, plan, planID := accuracyBenchmarkFixture(b)
	tracker, err := NewJoinOrderAccuracyTracker(16)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 16; i++ {
		feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
			planID, "warmup-"+strconv.Itoa(i), plan.EstimatedRowsAfterStep,
		)
		if feedbackErr != nil {
			b.Fatal(feedbackErr)
		}
		if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
			b.Fatal(observeErr)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		feedback, feedbackErr := NewJoinExecutionFeedbackForExecution(
			planID, "steady-"+strconv.Itoa(i), plan.EstimatedRowsAfterStep,
		)
		if feedbackErr != nil {
			b.Fatal(feedbackErr)
		}
		if observeErr := tracker.Observe(planID, relations, predicates, plan, feedback); observeErr != nil {
			b.Fatal(observeErr)
		}
	}
}


// BenchmarkJoinOrderStageFingerprintBatch compares the shared-preparation
// path with independently rebuilding each ordered prefix fingerprint.
func BenchmarkJoinOrderStageFingerprintBatch(b *testing.B) {
	relations, predicates, plan, _ := accuracyBenchmarkFixture(b)
	b.Run("batched", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := joinOrderStageFingerprints(relations, predicates, plan.RelationOrder); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("independent-prefix", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			for stage := 1; stage < len(plan.RelationOrder); stage++ {
				if _, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder[:stage+1]); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}

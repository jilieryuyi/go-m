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


// BenchmarkJoinOrderStageFingerprintBatchByGraphSize measures how shared
// scratch buffers behave as a chain-shaped Join graph grows.
func BenchmarkJoinOrderStageFingerprintBatchByGraphSize(b *testing.B) {
	for _, size := range []int{4, 16, 32, 64, 128} {
		relations := make([]JoinOrderRelation, size)
		order := make([]int, size)
		predicates := make([]JoinOrderPredicate, size-1)
		for i := 0; i < size; i++ {
			key := "k" + strconv.Itoa(i)
			relations[i] = JoinOrderRelation{
				Name: "R" + strconv.Itoa(i),
				Rows: uint64(100000 - i*100),
				DistinctKeys: map[string]uint64{key: uint64(1000 - i)},
				MaxKeyFrequency: map[string]uint64{key: uint64(20 + i)},
				KeyFrequencyHistogram: map[string][]uint64{key: {9, 2, 5, uint64(i)}},
				KeyFrequencyByValue: map[string]map[string]uint64{
					key: {"hot": uint64(i + 1), "cold": uint64(i + 2)},
				},
			}
			order[i] = i
			if i > 0 {
				predicates[i-1] = JoinOrderPredicate{
					LeftRelation: i - 1, RightRelation: i,
					LeftKey: "k" + strconv.Itoa(i-1), RightKey: key,
					ResidualSelectivityNumerator: 3,
					ResidualSelectivityDenominator: 7,
					ResidualKeyFrequencyByValue: map[string]uint64{"hot": 2, "cold": 1},
				}
			}
		}
		b.Run(strconv.Itoa(size)+"/batched", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := joinOrderStageFingerprints(relations, predicates, order); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(strconv.Itoa(size)+"/independent-prefix", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for stage := 1; stage < len(order); stage++ {
					if _, err := joinOrderStageFingerprint(relations, predicates, order[:stage+1]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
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

func BenchmarkJoinOrderStageFingerprintsByDensity(b *testing.B) {
	for _, size := range []int{8, 24} {
		relations := make([]JoinOrderRelation, size)
		order := make([]int, size)
		for i := range relations {
			key := "k" + strconv.Itoa(i)
			relations[i] = JoinOrderRelation{
				Name: "R" + strconv.Itoa(i),
				Rows: uint64(100000 - i),
				DistinctKeys: map[string]uint64{key: uint64(1000 - i)},
			}
			order[i] = i
		}
		for _, density := range []string{"sparse", "medium", "dense"} {
			var predicates []JoinOrderPredicate
			add := func(left, right int) {
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: left, RightRelation: right,
					LeftKey: "k" + strconv.Itoa(left), RightKey: "k" + strconv.Itoa(right),
				})
			}
			for i := 1; i < size; i++ {
				add(i-1, i)
			}
			if density != "sparse" {
				for i := 0; i < size; i++ {
					for j := i + 2; j < size; j++ {
						if density == "dense" || (j-i)%3 == 0 {
							add(i, j)
						}
					}
				}
			}
			name := strconv.Itoa(size) + "/" + density
			b.Run(name+"/batched", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					if _, err := joinOrderStageFingerprints(relations, predicates, order); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run(name+"/independent-prefix", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					for stage := 1; stage < size; stage++ {
						if _, err := joinOrderStageFingerprint(relations, predicates, order[:stage+1]); err != nil {
							b.Fatal(err)
						}
					}
				}
			})
		}
	}
}


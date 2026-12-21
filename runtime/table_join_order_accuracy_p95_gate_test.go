package runtime

import (
	"testing"
	"time"
)

func TestAdaptiveJoinFeedbackRejectsHighP95DespiteLowMean(t *testing.T) {
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 10, DistinctKeys: map[string]uint64{"a": 10}},
		{Name: "B", Rows: 10, DistinctKeys: map[string]uint64{"b": 10}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	feedback := joinOrderFeedbackForAllOrders(t, relations, predicates, [][]int{{0, 1}, {1, 0}}, 1000, 100, 4, now)
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                 3,
		MaxMeanAbsoluteErrorPercent:        50,
		MaxP95AbsoluteErrorPercent:         80,
		MaxEstimatedWorkRegressionPercent: 10000,
	}

	rejected, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, feedback,
		joinOrderStageAccuracyForFeedback(feedback, JoinOrderStageAccuracy{
			SampleCount:              4,
			MeanAbsoluteErrorPercent: 10,
			P50AbsoluteErrorPercent:  0,
			P95AbsoluteErrorPercent:  90,
			MaxAbsoluteErrorPercent:  90,
		}),
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.FeedbackApplied {
		t.Fatal("high P95 error must reject feedback even when mean error is low")
	}

	accepted, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, feedback,
		joinOrderStageAccuracyForFeedback(feedback, JoinOrderStageAccuracy{
			SampleCount:              4,
			MeanAbsoluteErrorPercent: 10,
			P50AbsoluteErrorPercent:  0,
			P95AbsoluteErrorPercent:  79,
			MaxAbsoluteErrorPercent:  90,
		}),
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.FeedbackApplied {
		t.Fatal("P95 below the configured threshold should permit feedback")
	}
}

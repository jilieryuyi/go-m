package runtime

import (
	"testing"
	"time"
)

func TestAdaptiveJoinFeedbackUsesConservativelyRoundedAccuracyGate(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 10, DistinctKeys: map[string]uint64{"a": 10}},
		{Name: "B", Rows: 10, DistinctKeys: map[string]uint64{"b": 10}},
	}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b",
	}}
	stageFeedback := joinOrderFeedbackForAllOrders(t, relations, predicates, [][]int{{0, 1}, {1, 0}}, 1000, 100, 4, now)
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                  3,
		MaxMeanAbsoluteErrorPercent:         59,
		MaxEstimatedWorkRegressionPercent: 10000,
	}

	accepted, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, stageFeedback,
		joinOrderStageAccuracyForFeedback(stageFeedback, JoinOrderStageAccuracy{SampleCount: 4, MeanAbsoluteErrorPercent: 58}),
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.FeedbackApplied {
		t.Fatal("accuracy strictly below the threshold should permit feedback")
	}

	rejected, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, stageFeedback,
		joinOrderStageAccuracyForFeedback(stageFeedback, JoinOrderStageAccuracy{SampleCount: 4, MeanAbsoluteErrorPercent: 59}),
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.FeedbackApplied {
		t.Fatal("accuracy equal to the threshold must fail closed")
	}
}

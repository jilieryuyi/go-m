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
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := joinOrderStageFingerprint(relations, predicates, baseline.RelationOrder)
	if err != nil {
		t.Fatal(err)
	}
	stageFeedback := []JoinOrderStageFeedback{{
		StageFingerprint: fingerprint,
		SampleCount:      4,
		ObservedRows:     1000,
		WeightPercent:    100,
		ObservedAt:       now,
	}}
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                  3,
		MaxMeanAbsoluteErrorPercent:         59,
		MaxEstimatedWorkRegressionPercent: 10000,
	}

	accepted, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, stageFeedback,
		map[string]JoinOrderStageAccuracy{fingerprint: {SampleCount: 4, MeanAbsoluteErrorPercent: 58}},
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.UsedHeuristic {
		t.Fatal("accuracy strictly below the threshold should permit feedback")
	}

	rejected, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, stageFeedback,
		map[string]JoinOrderStageAccuracy{fingerprint: {SampleCount: 4, MeanAbsoluteErrorPercent: 59}},
		freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.UsedHeuristic {
		t.Fatal("accuracy equal to the threshold must fail closed")
	}
}

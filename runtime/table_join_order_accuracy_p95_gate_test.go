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
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := joinOrderStageFingerprint(relations, predicates, baseline.RelationOrder)
	if err != nil {
		t.Fatal(err)
	}
	feedback := []JoinOrderStageFeedback{{
		StageFingerprint: fingerprint,
		SampleCount:      4,
		ObservedRows:     1000,
		WeightPercent:    100,
		ObservedAt:       now,
	}}
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                 3,
		MaxMeanAbsoluteErrorPercent:        50,
		MaxP95AbsoluteErrorPercent:         80,
		MaxEstimatedWorkRegressionPercent: 10000,
	}

	accuracy := map[string]JoinOrderStageAccuracy{
		fingerprint: {
			SampleCount:              4,
			MeanAbsoluteErrorPercent: 10,
			P50AbsoluteErrorPercent:  0,
			P95AbsoluteErrorPercent:  90,
			MaxAbsoluteErrorPercent:  90,
		},
	}
	rejected, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, feedback, accuracy, freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.UsedHeuristic {
		t.Fatal("high P95 error must reject feedback even when mean error is low")
	}

	accuracy[fingerprint] = JoinOrderStageAccuracy{
		SampleCount:              4,
		MeanAbsoluteErrorPercent: 10,
		P50AbsoluteErrorPercent:  0,
		P95AbsoluteErrorPercent:  79,
		MaxAbsoluteErrorPercent:  90,
	}
	accepted, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, feedback, accuracy, freshness, policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted.UsedHeuristic {
		t.Fatal("P95 below the configured threshold should permit feedback")
	}
}

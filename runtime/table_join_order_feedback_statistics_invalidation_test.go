package runtime

import (
	"testing"
	"time"
)

// TestAdaptiveJoinFeedbackIsInvalidatedByStatisticsChanges protects the
// fingerprint boundary between execution evidence and the statistics snapshot
// that produced it. A feedback item collected for one snapshot must never be
// reused after any optimizer-relevant relation statistic changes.
func TestAdaptiveJoinFeedbackIsInvalidatedByStatisticsChanges(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	baseRelations := []JoinOrderRelation{
		{
			Name: "A",
			Rows: 100,
			DistinctKeys: map[string]uint64{"a": 20},
			MaxKeyFrequency: map[string]uint64{"a": 12},
			KeyFrequencyHistogram: map[string][]uint64{"a": {1, 2, 4, 12}},
			KeyFrequencyByValue: map[string]map[string]uint64{"a": {"hot": 12, "cold": 1}},
		},
		{
			Name: "B",
			Rows: 80,
			DistinctKeys: map[string]uint64{"b": 16},
		},
	}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b",
	}}

	initial, err := OptimizeInnerJoinOrder(baseRelations, predicates)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := joinOrderStageFingerprint(baseRelations, predicates, initial.RelationOrder)
	if err != nil {
		t.Fatal(err)
	}
	feedback := []JoinOrderStageFeedback{{
		StageFingerprint: fingerprint,
		SampleCount: 5,
		ObservedRows: 900,
		WeightPercent: 100,
		ObservedAt: now,
	}}
	accuracy := map[string]JoinOrderStageAccuracy{
		fingerprint: {SampleCount: 5, MeanAbsoluteErrorPercent: 0},
	}
	freshness := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples: 3,
		MaxMeanAbsoluteErrorPercent: 100,
		MaxEstimatedWorkRegressionPercent: 10000,
	}

	tests := []struct {
		name   string
		mutate func([]JoinOrderRelation)
	}{
		{
			name: "row count",
			mutate: func(relations []JoinOrderRelation) { relations[0].Rows++ },
		},
		{
			name: "distinct key count",
			mutate: func(relations []JoinOrderRelation) { relations[0].DistinctKeys["a"]++ },
		},
		{
			name: "maximum key frequency",
			mutate: func(relations []JoinOrderRelation) { relations[0].MaxKeyFrequency["a"]++ },
		},
		{
			name: "frequency histogram",
			mutate: func(relations []JoinOrderRelation) { relations[0].KeyFrequencyHistogram["a"][0]++ },
		},
		{
			name: "value frequency distribution",
			mutate: func(relations []JoinOrderRelation) { relations[0].KeyFrequencyByValue["a"]["hot"]++ },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			relations := cloneJoinOrderRelationsForFeedbackTest(baseRelations)
			test.mutate(relations)

			changedFingerprint, err := joinOrderStageFingerprint(relations, predicates, initial.RelationOrder)
			if err != nil {
				t.Fatal(err)
			}
			if changedFingerprint == fingerprint {
				t.Fatal("statistics mutation did not change the stage fingerprint")
			}

			got, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
				relations, predicates, feedback, accuracy, freshness, policy,
			)
			if err != nil {
				t.Fatal(err)
			}
			if got.UsedHeuristic {
				t.Fatal("feedback from the previous statistics snapshot was applied")
			}
			for stage, evidence := range got.CardinalityEvidenceAfterStep {
				if evidence == JoinCardinalityEvidenceFeedbackAdjusted {
					t.Fatalf("stage %d consumed stale feedback after statistics changed", stage)
				}
			}
		})
	}

	t.Run("expired feedback", func(t *testing.T) {
		// Keep the statistics fingerprint unchanged and reject the observation
		// solely because its execution timestamp is outside the freshness window.
		expiredPolicy := JoinOrderStageFeedbackPolicy{
			Now: now.Add(2 * time.Hour),
			MaxAge: time.Hour,
		}
		got, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
			baseRelations, predicates, feedback, accuracy, expiredPolicy, policy,
		)
		if err != nil {
			t.Fatal(err)
		}
		if got.UsedHeuristic {
			t.Fatal("expired execution feedback was applied")
		}
		for stage, evidence := range got.CardinalityEvidenceAfterStep {
			if evidence == JoinCardinalityEvidenceFeedbackAdjusted {
				t.Fatalf("stage %d consumed expired feedback", stage)
			}
		}
	})
}

func cloneJoinOrderRelationsForFeedbackTest(relations []JoinOrderRelation) []JoinOrderRelation {
	cloned := make([]JoinOrderRelation, len(relations))
	for i, relation := range relations {
		cloned[i] = relation
		cloned[i].DistinctKeys = cloneJoinDistinct(relation.DistinctKeys)
		cloned[i].MaxKeyFrequency = cloneJoinDistinct(relation.MaxKeyFrequency)
		cloned[i].KeyFrequencyHistogram = make(map[string][]uint64, len(relation.KeyFrequencyHistogram))
		for key, values := range relation.KeyFrequencyHistogram {
			cloned[i].KeyFrequencyHistogram[key] = append([]uint64(nil), values...)
		}
		cloned[i].KeyFrequencyByValue = cloneJoinValueFrequencies(relation.KeyFrequencyByValue)
	}
	return cloned
}

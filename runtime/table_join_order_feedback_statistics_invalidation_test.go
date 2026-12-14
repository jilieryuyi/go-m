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
	// Join stage fingerprints are order-sensitive, so one fingerprint only
	// covers the order that produced it. Fingerprint both legal two-relation
	// orders here; otherwise the optimizer can satisfy the optimizer's cost
	// search with the un-fingerprinted order and the "feedback applied" case
	// would never apply any feedback at all.
	var fingerprints []string
	for _, order := range [][]int{{0, 1}, {1, 0}} {
		ordered, orderErr := joinOrderStageFingerprints(baseRelations, predicates, order)
		if orderErr != nil {
			t.Fatal(orderErr)
		}
		fingerprints = append(fingerprints, ordered...)
	}
	if len(fingerprints) != 2 {
		t.Fatalf("expected one stage fingerprint per candidate order, got %d", len(fingerprints))
	}
	feedback := make([]JoinOrderStageFeedback, 0, len(fingerprints))
	accuracy := make(map[string]JoinOrderStageAccuracy, len(fingerprints))
	for _, fingerprint := range fingerprints {
		feedback = append(feedback, JoinOrderStageFeedback{
			StageFingerprint: fingerprint,
			SampleCount:      5,
			ObservedRows:     900,
			WeightPercent:    100,
			ObservedAt:       now,
		})
		accuracy[fingerprint] = JoinOrderStageAccuracy{SampleCount: 5, MeanAbsoluteErrorPercent: 0}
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
			if known := joinOrderStageFingerprintSet(fingerprints); known[changedFingerprint] {
				t.Fatal("statistics mutation did not change the stage fingerprint")
			}

			got, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
				relations, predicates, feedback, accuracy, freshness, policy,
			)
			if err != nil {
				t.Fatal(err)
			}
			if got.FeedbackApplied {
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
		if got.FeedbackApplied {
			t.Fatal("expired execution feedback was applied")
		}
		for stage, evidence := range got.CardinalityEvidenceAfterStep {
			if evidence == JoinCardinalityEvidenceFeedbackAdjusted {
				t.Fatalf("stage %d consumed expired feedback", stage)
			}
		}
	})

	t.Run("statistics generations A-B-C-A", func(t *testing.T) {
		generationB := cloneJoinOrderRelationsForFeedbackTest(baseRelations)
		generationB[0].Rows++
		generationC := cloneJoinOrderRelationsForFeedbackTest(baseRelations)
		generationC[0].DistinctKeys["a"]++

		generations := []struct {
			name      string
			relations []JoinOrderRelation
			wantApply bool
		}{
			{name: "A initial", relations: baseRelations, wantApply: true},
			{name: "B", relations: generationB, wantApply: false},
			{name: "C", relations: generationC, wantApply: false},
			{name: "A restored", relations: baseRelations, wantApply: true},
		}

		for _, generation := range generations {
			t.Run(generation.name, func(t *testing.T) {
				got, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
					generation.relations, predicates, feedback, accuracy, freshness, policy,
				)
				if err != nil {
					t.Fatal(err)
				}
				if got.FeedbackApplied != generation.wantApply {
					t.Fatalf("feedback applied = %t, want %t for generation %s",
						got.FeedbackApplied, generation.wantApply, generation.name)
				}
				for stage, evidence := range got.CardinalityEvidenceAfterStep {
					adjusted := evidence == JoinCardinalityEvidenceFeedbackAdjusted
					if adjusted != generation.wantApply {
						t.Fatalf("stage %d feedback-adjusted = %t, want %t for generation %s",
							stage, adjusted, generation.wantApply, generation.name)
					}
				}
			})
		}
	})
}

// joinOrderStageFingerprintSet indexes stage fingerprints for membership tests.
func joinOrderStageFingerprintSet(fingerprints []string) map[string]bool {
	set := make(map[string]bool, len(fingerprints))
	for _, fingerprint := range fingerprints { set[fingerprint] = true }
	return set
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

// benchmarkJoinOrderFeedbackFixture builds a deterministic chain-shaped Join
// graph large enough to exercise optimizer bookkeeping without I/O.
func benchmarkJoinOrderFeedbackFixture() ([]JoinOrderRelation, []JoinOrderPredicate) {
	const relationCount = 10
	relations := make([]JoinOrderRelation, relationCount)
	predicates := make([]JoinOrderPredicate, 0, relationCount-1)
	for i := 0; i < relationCount; i++ {
		key := "k"
		relations[i] = JoinOrderRelation{
			Name:         string(rune('A' + i)),
			Rows:         uint64(1000 + i*137),
			DistinctKeys: map[string]uint64{key: uint64(80 + i*7)},
		}
		if i > 0 {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i - 1,
				RightRelation: i,
				LeftKey: key,
				RightKey: key,
			})
		}
	}
	return relations, predicates
}

// BenchmarkJoinOrderOptimizerTenRelations measures planning cost for a
// ten-relation Join graph. Keep fixture construction outside the timer.
func BenchmarkJoinOrderOptimizerTenRelations(b *testing.B) {
	relations, predicates := benchmarkJoinOrderFeedbackFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkJoinOrderStageFingerprint measures the cost of deriving stable
// stage identities independently from the optimizer's search cost.
func BenchmarkJoinOrderStageFingerprint(b *testing.B) {
	relations, predicates := benchmarkJoinOrderFeedbackFixture()
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder); err != nil {
			b.Fatal(err)
		}
	}
}

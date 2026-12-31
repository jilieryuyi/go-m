package runtime

import (
	"reflect"
	"testing"
	"time"
)

func TestDiagnoseJoinOrderStageFeedbackForPlanClassifiesEveryOutcome(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 10, DistinctKeys: map[string]uint64{"a": 10}},
		{Name: "B", Rows: 10, DistinctKeys: map[string]uint64{"b": 10}},
		{Name: "C", Rows: 10, DistinctKeys: map[string]uint64{"c": 10}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "b", RightKey: "c"},
	}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1, 2}}
	fpAB, err := joinOrderStageFingerprint(relations, predicates, []int{0, 1})
	if err != nil { t.Fatal(err) }
	fpABC, err := joinOrderStageFingerprint(relations, predicates, []int{0, 1, 2})
	if err != nil { t.Fatal(err) }
	other, err := joinOrderStageFingerprint(relations, predicates, []int{1, 0})
	if err != nil { t.Fatal(err) }
	feedback := []JoinOrderStageFeedback{
		{StageFingerprint: fpAB, SampleCount: 3, WeightPercent: 80, ObservedAt: now.Add(-2*time.Hour)},
		{StageFingerprint: fpABC, SampleCount: 3, WeightPercent: 80, ObservedAt: now.Add(-5*time.Hour)},
		{StageFingerprint: other, SampleCount: 3, WeightPercent: 80, ObservedAt: now.Add(-time.Hour)},
		{StageFingerprint: "expired", SampleCount: 3, WeightPercent: 80, ObservedAt: now.Add(-10*time.Hour)},
		{StageFingerprint: "unknown", SampleCount: 3, WeightPercent: 80},
		{StageFingerprint: "future", SampleCount: 3, WeightPercent: 80, ObservedAt: now.Add(time.Hour)},
		{StageFingerprint: "zero", SampleCount: 3, WeightPercent: 1, ObservedAt: now.Add(-9*time.Hour)},
	}
	before := append([]JoinOrderStageFeedback(nil), feedback...)
	got, summary, err := DiagnoseJoinOrderStageFeedbackForPlan(
		relations, predicates, plan, feedback,
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: 10*time.Hour})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(feedback, before) { t.Fatal("diagnostic mutated input feedback") }
	if summary.Total != 7 || summary.Matched != 2 || summary.Applied != 0 ||
		summary.Decayed != 2 || summary.Unmatched != 5 || summary.Expired != 0 ||
		summary.UnknownTime != 0 || summary.FutureTime != 0 || summary.ZeroWeight != 0 {
		t.Fatalf("unexpected diagnostic summary: %+v", summary)
	}
	byFingerprint := make(map[string]JoinOrderStageFeedbackDiagnostic)
	for _, item := range got { byFingerprint[item.StageFingerprint] = item }
	if byFingerprint[fpAB].Status != JoinFeedbackDiagnosticDecayed ||
		byFingerprint[fpAB].EffectiveWeightPercent != 64 ||
		byFingerprint[fpABC].Status != JoinFeedbackDiagnosticDecayed ||
		byFingerprint[fpABC].EffectiveWeightPercent != 40 {
		t.Fatalf("unexpected decayed weights: %+v %+v", byFingerprint[fpAB], byFingerprint[fpABC])
	}
	for _, fingerprint := range []string{other, "expired", "unknown", "future", "zero"} {
		if byFingerprint[fingerprint].Status != JoinFeedbackDiagnosticUnmatched {
			t.Fatalf("unmatched evidence %q was incorrectly classified: %+v", fingerprint, byFingerprint[fingerprint])
		}
	}
}

func TestDiagnoseJoinOrderStageFeedbackForPlanReportsAppliedAndZeroWeight(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{
		{Name: "A", Rows: 1, DistinctKeys: map[string]uint64{"a": 1}},
		{Name: "B", Rows: 1, DistinctKeys: map[string]uint64{"b": 1}},
	}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}
	fp, err := joinOrderStageFingerprint(relations, predicates, plan.RelationOrder)
	if err != nil { t.Fatal(err) }
	got, summary, err := DiagnoseJoinOrderStageFeedbackForPlan(
		relations, predicates, plan,
		[]JoinOrderStageFeedback{
			{StageFingerprint: fp, SampleCount: 2, WeightPercent: 60, ObservedAt: now},
		},
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour})
	if err != nil { t.Fatal(err) }
	if len(got) != 1 || got[0].Status != JoinFeedbackDiagnosticApplied ||
		got[0].EffectiveWeightPercent != 60 || summary.Applied != 1 {
		t.Fatalf("expected applied diagnostic, got %+v %+v", got, summary)
	}
	got, summary, err = DiagnoseJoinOrderStageFeedbackForPlan(
		relations, predicates, plan,
		[]JoinOrderStageFeedback{
			{StageFingerprint: fp, SampleCount: 2, WeightPercent: 1, ObservedAt: now.Add(-59*time.Minute)},
		},
		JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour})
	if err != nil { t.Fatal(err) }
	if got[0].Status != JoinFeedbackDiagnosticZeroWeight || summary.ZeroWeight != 1 {
		t.Fatalf("expected zero-weight diagnostic, got %+v %+v", got, summary)
	}
}

func TestDiagnoseJoinOrderStageFeedbackForPlanRejectsInvalidInput(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{{Name: "A"}, {Name: "B"}}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}}
	policy := JoinOrderStageFeedbackPolicy{Now: now, MaxAge: time.Hour}
	if _, _, err := DiagnoseJoinOrderStageFeedbackForPlan(relations, predicates, plan, nil, policy); err != nil {
		t.Fatalf("empty feedback should be valid: %v", err)
	}
	if _, _, err := DiagnoseJoinOrderStageFeedbackForPlan(relations, predicates, plan, nil, JoinOrderStageFeedbackPolicy{}); err == nil {
		t.Fatal("expected invalid policy error")
	}
	dup := []JoinOrderStageFeedback{{StageFingerprint: "x", SampleCount: 1}, {StageFingerprint: "x", SampleCount: 1}}
	if _, _, err := DiagnoseJoinOrderStageFeedbackForPlan(relations, predicates, plan, dup, policy); err == nil {
		t.Fatal("expected duplicate fingerprint error")
	}
	invalid := []JoinOrderStageFeedback{{StageFingerprint: "x", SampleCount: 1, WeightPercent: 101}}
	if _, _, err := DiagnoseJoinOrderStageFeedbackForPlan(relations, predicates, plan, invalid, policy); err == nil {
		t.Fatal("expected invalid weight error")
	}
}

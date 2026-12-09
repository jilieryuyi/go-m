package runtime

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestBuildJoinOrderExplainReportProjectsOptimizerAndFeedback(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{
		{Name: "Customers", Rows: 100, DistinctKeys: map[string]uint64{"id": 100}},
		{Name: "Orders", Rows: 500, DistinctKeys: map[string]uint64{"customer_id": 100}},
		{Name: "Items", Rows: 2000, DistinctKeys: map[string]uint64{"order_id": 500}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "customer_id"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "id", RightKey: "order_id"},
	}
	plan := JoinOrderPlan{
		RelationOrder: []int{0, 1, 2},
		EstimatedRowsAfterStep: []uint64{500, 2000},
		CardinalityEvidenceAfterStep: []JoinCardinalityEvidence{JoinCardinalityEvidenceExact, JoinCardinalityEvidenceFeedbackAdjusted},
		EvidenceCoverageBasisPointsAfterStep: []uint16{10000, 7500},
		EstimatedWork: 2500,
		UsedHeuristic: true,
		FeedbackRejectedReason: "one stale item ignored",
	}
	fp, err := joinOrderStageFingerprint(relations, predicates, []int{0, 1})
	if err != nil { t.Fatal(err) }
	feedback := []JoinOrderStageFeedback{{
		StageFingerprint: fp, SampleCount: 4, ObservedRows: 450,
		WeightPercent: 80, ObservedAt: now.Add(-time.Hour),
	}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join", Children: []TablePlanNode{
		{ID: "n0.0", Operation: "Scan"},
		{ID: "n0.1", Operation: "Scan"},
	}}
	before := append([]JoinOrderStageFeedback(nil), feedback...)
	report, err := BuildJoinOrderExplainReport(tablePlan, relations, predicates, plan, feedback,
		JoinOrderExplainPolicyAt(now, 10*time.Hour))
	if err != nil { t.Fatal(err) }
	if len(report.Stages) != 2 || report.Stages[0].RelationName != "Orders" ||
		report.Stages[1].RelationName != "Items" {
		t.Fatalf("unexpected stage projection: %+v", report.Stages)
	}
	if report.Stages[0].EstimatedRows != 500 ||
		report.Stages[0].CardinalityEvidence != "exact" ||
		report.Stages[0].EvidenceCoverageBasisPoints != 10000 {
		t.Fatalf("optimizer metadata not projected: %+v", report.Stages[0])
	}
	if report.Stages[0].Feedback == nil ||
		report.Stages[0].Feedback.Status != JoinFeedbackDiagnosticDecayed ||
		report.Stages[0].Feedback.EffectiveWeightPercent != 72 ||
		report.Stages[1].Feedback != nil {
		t.Fatalf("feedback was not joined to exact stage: %+v", report.Stages)
	}
	if report.FeedbackSummary.Total != 1 || report.FeedbackSummary.Decayed != 1 {
		t.Fatalf("unexpected feedback summary: %+v", report.FeedbackSummary)
	}
	if report.TablePlanFingerprint == "" || report.JoinPlanFingerprint == "" ||
		report.SchemaVersion != 1 || report.EstimatedWork != 2500 ||
		!report.UsedHeuristic || report.FeedbackRejectedReason == "" {
		t.Fatalf("missing explain metadata: %+v", report)
	}
	if len(report.RelationOrder) != 3 || report.RelationOrder[0] != 0 {
		t.Fatalf("relation order not detached: %v", report.RelationOrder)
	}
	if len(feedback) != len(before) || feedback[0] != before[0] {
		t.Fatal("report builder mutated feedback")
	}
	report.Plan.Children[0].Operation = "mutated"
	if tablePlan.Children[0].Operation != "Scan" {
		t.Fatal("report plan aliases caller's plan")
	}
}

func TestExplainJoinOrderJSONIsValidAndStable(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{{Name: "A", Rows: 1}, {Name: "B", Rows: 1}}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	plan := JoinOrderPlan{RelationOrder: []int{0, 1}, EstimatedRowsAfterStep: []uint64{1}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	policy := JoinOrderExplainPolicyAt(now, time.Hour)
	first, err := ExplainJoinOrderJSON(tablePlan, relations, predicates, plan, nil, policy)
	if err != nil { t.Fatal(err) }
	second, err := ExplainJoinOrderJSON(tablePlan, relations, predicates, plan, nil, policy)
	if err != nil { t.Fatal(err) }
	if string(first) != string(second) { t.Fatal("JSON explain output is not deterministic") }
	var decoded JoinOrderExplainReport
	if err := json.Unmarshal(first, &decoded); err != nil { t.Fatalf("invalid JSON: %v", err) }
	if decoded.SchemaVersion != 1 || len(decoded.Stages) != 1 {
		t.Fatalf("unexpected decoded report: %+v", decoded)
	}
	if !strings.Contains(string(first), "\"feedbackSummary\"") {
		t.Fatal("JSON report omits feedback summary")
	}
}

func TestBuildJoinOrderExplainReportRejectsInvalidPlan(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relations := []JoinOrderRelation{{Name: "A"}, {Name: "B"}}
	predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "b"}}
	_, err := BuildJoinOrderExplainReport(TablePlanNode{}, relations, predicates,
		JoinOrderPlan{RelationOrder: []int{0, 2}}, nil, JoinOrderExplainPolicyAt(now, time.Hour))
	if err == nil { t.Fatal("expected invalid relation order error") }
	_, err = BuildJoinOrderExplainReport(TablePlanNode{}, relations, predicates,
		JoinOrderPlan{RelationOrder: []int{0, 1}}, nil, JoinOrderStageFeedbackPolicy{})
	if err == nil { t.Fatal("expected invalid diagnostic policy error") }
}

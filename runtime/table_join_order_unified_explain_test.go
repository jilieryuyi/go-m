package runtime

import (
	"encoding/json"
	"reflect"
	"testing"
)

func unifiedExplainFixture() (TablePlanNode, []JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: string(rune('A' + i)),
			Rows: uint64(100 + i*31),
			DistinctKeys: map[string]uint64{"k": uint64(9 + i*2)},
		}
	}
	predicates := make([]JoinOrderPredicate, 0, 15)
	for left := range relations {
		for right := left + 1; right < len(relations); right++ {
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k",
			})
		}
	}
	plan := TablePlanNode{ID: "root", Operation: "Join", Children: []TablePlanNode{
		{ID: "left", Operation: "Scan"}, {ID: "right", Operation: "Scan"},
	}}
	return plan, relations, predicates
}

func TestBuildJoinOrderExplainReportWithFrontierUnifiesActualOptimizerDecisions(t *testing.T) {
	tablePlan, relations, predicates := unifiedExplainFixture()
	_, expectedFrontier, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, 0)
	if err != nil { t.Fatal(err) }
	report, err := BuildJoinOrderExplainReportWithFrontier(
		tablePlan, relations, predicates, nil, JoinOrderStageFeedbackPolicy{}, 0,
	)
	if err != nil { t.Fatal(err) }
	if report.SchemaVersion != 2 || report.Frontier == nil {
		t.Fatalf("unified report missing schema-v2 frontier section: %+v", report)
	}
	if len(report.RelationOrder) != len(relations) || len(report.Stages) != len(relations)-1 {
		t.Fatalf("unified report missing selected plan stages: %+v", report)
	}
	if !reflect.DeepEqual(report.Frontier, &expectedFrontier) {
		t.Fatalf("frontier explain does not match actual optimizer diagnostics")
	}
	if report.JoinPlanFingerprint == "" || report.TablePlanFingerprint == "" {
		t.Fatalf("unified report missing fingerprints: %+v", report)
	}
}

func TestExplainJoinOrderWithFrontierJSONIsStableAndVersioned(t *testing.T) {
	tablePlan, relations, predicates := unifiedExplainFixture()
	first, err := ExplainJoinOrderWithFrontierJSON(tablePlan, relations, predicates, nil, JoinOrderStageFeedbackPolicy{}, 0)
	if err != nil { t.Fatal(err) }
	second, err := ExplainJoinOrderWithFrontierJSON(tablePlan, relations, predicates, nil, JoinOrderStageFeedbackPolicy{}, 0)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(first, second) { t.Fatal("unified explain JSON is not deterministic") }
	var decoded JoinOrderExplainReport
	if err := json.Unmarshal(first, &decoded); err != nil { t.Fatal(err) }
	if decoded.SchemaVersion != 2 || decoded.Frontier == nil {
		t.Fatalf("decoded report missing unified frontier section: %+v", decoded)
	}
}

func TestBuildJoinOrderExplainReportWithFrontierRejectsInvalidFeedback(t *testing.T) {
	tablePlan, relations, predicates := unifiedExplainFixture()
	feedback := []JoinOrderStageFeedback{{StageFingerprint: "bad", SampleCount: 1, WeightPercent: 101}}
	if _, err := BuildJoinOrderExplainReportWithFrontier(
		tablePlan, relations, predicates, feedback, JoinOrderStageFeedbackPolicy{}, 0,
	); err == nil {
		t.Fatal("expected invalid feedback to be rejected")
	}
}

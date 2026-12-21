package runtime

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// unifiedExplainTestPolicy returns a fixed-clock feedback policy. Diagnostics
// reject a zero Now so freshness decay can never depend on wall-clock time.
// Keep this integration fixture below the optimizer's unbounded default frontier.
// The explicit cap still exercises real pruning decisions and makes the test
// deterministic in runtime under the race detector.
const unifiedExplainTestFrontierLimit = 32

func unifiedExplainTestPolicy() JoinOrderStageFeedbackPolicy {
	return JoinOrderStageFeedbackPolicy{Now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), MaxAge: time.Hour}
}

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
	_, expectedFrontier, err := OptimizeInnerJoinOrderWithFrontierExplain(relations, predicates, nil, unifiedExplainTestFrontierLimit)
	if err != nil { t.Fatal(err) }
	report, err := BuildJoinOrderExplainReportWithFrontier(
		tablePlan, relations, predicates, nil, unifiedExplainTestPolicy(), unifiedExplainTestFrontierLimit,
	)
	if err != nil { t.Fatal(err) }
	if report.SchemaVersion != 2 || report.Frontier == nil || report.DecisionGraph == nil {
		t.Fatalf("unified report missing schema-v2 frontier or decision graph: %+v", report)
	}
	if report.DecisionGraph.SchemaVersion != 1 ||
		len(report.DecisionGraph.Nodes) == 0 ||
		len(report.DecisionGraph.Edges) == 0 {
		t.Fatalf("unified report contains an empty or invalid decision graph: %+v", report.DecisionGraph)
	}
	if len(report.DecisionGraph.Nodes) > report.DecisionGraph.NodeLimit ||
		len(report.DecisionGraph.Edges) > report.DecisionGraph.EdgeLimit {
		t.Fatalf("decision graph exceeded resource limits: %+v", report.DecisionGraph)
	}
	if len(report.RelationOrder) != len(relations) || len(report.Stages) != len(relations)-1 {
		t.Fatalf("unified report missing selected plan stages: %+v", report)
	}
	if !reflect.DeepEqual(report.Frontier, &expectedFrontier) {
		t.Fatalf("frontier explain does not match actual optimizer diagnostics")
	}
	lineage := report.Frontier.SelectedLineage
	if len(lineage) != len(report.RelationOrder) {
		t.Fatalf("selected lineage has %d steps, want %d: %+v", len(lineage), len(report.RelationOrder), lineage)
	}
	prefix := make([]int, 0, len(lineage))
	for ordinal, step := range lineage {
		if step.Ordinal != ordinal || step.RelationIndex != report.RelationOrder[ordinal] ||
			step.RelationName != relations[step.RelationIndex].Name {
			t.Fatalf("lineage step %d does not match selected plan: %+v", ordinal, step)
		}
		prefix = append(prefix, step.RelationIndex)
		if !reflect.DeepEqual(step.RelationOrder, prefix) {
			t.Fatalf("lineage prefix at step %d = %v, want %v", ordinal, step.RelationOrder, prefix)
		}
		if ordinal == 0 {
			if len(step.PredicateIndexes) != 0 || step.EstimatedWork != 0 {
				t.Fatalf("root lineage node must have no predicates and zero work: %+v", step)
			}
		} else {
			if len(step.PredicateIndexes) == 0 {
				t.Fatalf("non-root lineage step %d has no connecting predicates", ordinal)
			}
			for _, predicateIndex := range step.PredicateIndexes {
				if predicateIndex < 0 || predicateIndex >= len(predicates) {
					t.Fatalf("lineage step %d has invalid predicate index %d", ordinal, predicateIndex)
				}
				predicate := predicates[predicateIndex]
				priorContains := false
				for _, prior := range prefix[:len(prefix)-1] {
					if prior == predicate.LeftRelation || prior == predicate.RightRelation { priorContains = true }
				}
				connectsNew := predicate.LeftRelation == step.RelationIndex || predicate.RightRelation == step.RelationIndex
				if !priorContains || !connectsNew {
					t.Fatalf("predicate %d does not connect new relation %d to prior prefix %v", predicateIndex, step.RelationIndex, prefix[:len(prefix)-1])
				}
			}
		}
	}
	if report.JoinPlanFingerprint == "" || report.TablePlanFingerprint == "" {
		t.Fatalf("unified report missing fingerprints: %+v", report)
	}
}

func TestExplainJoinOrderWithFrontierJSONIsStableAndVersioned(t *testing.T) {
	tablePlan, relations, predicates := unifiedExplainFixture()
	first, err := ExplainJoinOrderWithFrontierJSON(tablePlan, relations, predicates, nil, unifiedExplainTestPolicy(), unifiedExplainTestFrontierLimit)
	if err != nil { t.Fatal(err) }
	second, err := ExplainJoinOrderWithFrontierJSON(tablePlan, relations, predicates, nil, unifiedExplainTestPolicy(), unifiedExplainTestFrontierLimit)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(first, second) { t.Fatal("unified explain JSON is not deterministic") }
	var decoded JoinOrderExplainReport
	if err := json.Unmarshal(first, &decoded); err != nil { t.Fatal(err) }
	if decoded.SchemaVersion != 2 || decoded.Frontier == nil || decoded.DecisionGraph == nil {
		t.Fatalf("decoded report missing unified frontier or decision graph: %+v", decoded)
	}
	if decoded.DecisionGraph.SchemaVersion != 1 || len(decoded.DecisionGraph.Nodes) == 0 {
		t.Fatalf("decoded decision graph is missing or invalid: %+v", decoded.DecisionGraph)
	}
}

func TestBuildJoinOrderExplainReportWithFrontierRejectsInvalidFeedback(t *testing.T) {
	tablePlan, relations, predicates := unifiedExplainFixture()
	feedback := []JoinOrderStageFeedback{{StageFingerprint: "bad", SampleCount: 1, WeightPercent: 101}}
	if _, err := BuildJoinOrderExplainReportWithFrontier(
		tablePlan, relations, predicates, feedback, unifiedExplainTestPolicy(), unifiedExplainTestFrontierLimit,
	); err == nil {
		t.Fatal("expected invalid feedback to be rejected")
	}
}

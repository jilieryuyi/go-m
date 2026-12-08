package runtime

import "testing"

func TestJoinExecutionFeedbackFromStatsUsesExactNodeAttribution(t *testing.T) {
	snapshot := TableExecutionStatsSnapshot{
		Nodes: map[string]TableOperatorStats{
			"join-b": {BuildRows: 20, RowsOut: 13, RowsOutObserved: true, ProbeRows: 10, CandidatePairs: 8, CandidatePairsObserved: true, Matches: 6, UnmatchedLeft: 2},
			"join-a": {BuildRows: 5, ProbeRows: 7, CandidatePairs: 9, Matches: 4, UnmatchedRight: 1},
			"filter": {RowsIn: 100},
		},
		NodeOperations: map[string]string{"join-b": "Join", "join-a": "Join", "filter": "Filter"},
		Operators: map[string]TableOperatorStats{"Join": {BuildRows: 25, ProbeRows: 17}},
	}
	feedback, joins, err := JoinExecutionFeedbackFromStats("plan-x", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if feedback.PlanID != "plan-x" || len(feedback.ActualRowsAfterStep) != 0 {
		t.Fatalf("unexpected cardinality feedback: %+v", feedback)
	}
	if len(joins) != 2 || joins[0].NodeID != "join-a" || joins[1].NodeID != "join-b" {
		t.Fatalf("Join nodes are not deterministically ordered: %+v", joins)
	}
	if joins[1].BuildRows != 20 || joins[1].RowsOut != 13 || !joins[1].RowsOutObserved || joins[1].ProbeRows != 10 || joins[1].Matches != 6 || !joins[1].CandidatePairsObserved {
		t.Fatalf("Join telemetry lost: %+v", joins[1])
	}
}

func TestJoinExecutionFeedbackFromStatsRejectsEmptyPlanID(t *testing.T) {
	if _, _, err := JoinExecutionFeedbackFromStats("", TableExecutionStatsSnapshot{}); err == nil {
		t.Fatal("expected empty plan ID to fail")
	}
}

func TestJoinExecutionFeedbackFromStatsDoesNotGuessAmbiguousNodes(t *testing.T) {
	snapshot := TableExecutionStatsSnapshot{
		Operators: map[string]TableOperatorStats{"Join": {BuildRows: 99}},
		Nodes: map[string]TableOperatorStats{"node-1": {BuildRows: 3}},
		NodeOperations: map[string]string{"node-1": "Filter"},
		UnattributedOperators: []string{"Join"},
	}
	_, joins, err := JoinExecutionFeedbackFromStats("plan-x", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(joins) != 0 {
		t.Fatalf("ambiguous operator telemetry was attributed: %+v", joins)
	}
}


func TestJoinExecutionFeedbackFromStatsInPlanOrderPreservesMeasuredZero(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10, 4}}
	snapshot := TableExecutionStatsSnapshot{
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{
			"node-z": {RowsOut: 0, RowsOutObserved: true},
			"node-a": {RowsOut: 4, RowsOutObserved: true},
		},
		NodeOperations: map[string]string{"node-z": "Join", "node-a": "Join"},
	}
	feedback, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, snapshot, []string{"node-z", "node-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(feedback.ActualRowsAfterStep) != 2 || feedback.ActualRowsAfterStep[0] != 0 || feedback.ActualRowsAfterStep[1] != 4 {
		t.Fatalf("plan order or measured zero was lost: %+v", feedback)
	}
	errors, summary, err := AnalyzeJoinExecutionFeedbackFromStats("plan-1", plan, snapshot, []string{"node-z", "node-a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(errors) != 2 || summary.Steps != 2 {
		t.Fatalf("unexpected cardinality analysis: errors=%+v summary=%+v", errors, summary)
	}
}

func TestJoinExecutionFeedbackFromStatsInPlanOrderRejectsIncompleteOrUnobserved(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10}}
	base := TableExecutionStatsSnapshot{
		Closed: true,
		Nodes: map[string]TableOperatorStats{"join-1": {RowsOut: 0}},
		NodeOperations: map[string]string{"join-1": "Join"},
	}
	if _, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, base, []string{"join-1"}); err == nil {
		t.Fatal("expected unobserved zero cardinality to be rejected")
	}
	base.Nodes["join-1"] = TableOperatorStats{RowsOutObserved: true}
	base.Completed = false
	if _, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, base, []string{"join-1"}); err == nil {
		t.Fatal("expected incomplete execution snapshot to be rejected")
	}
	base.Completed = true
	if _, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, base, []string{"join-1", "join-2"}); err == nil {
		t.Fatal("expected mismatched mapping length to be rejected")
	}
}


func TestJoinExecutionFeedbackFromStatsCarriesExecutionID(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{2}}
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-2026-001",
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"join-0": {RowsOut: 2, RowsOutObserved: true}},
		NodeOperations: map[string]string{"join-0": "Join"},
	}
	feedback, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, snapshot, []string{"join-0"})
	if err != nil { t.Fatal(err) }
	if feedback.ExecutionID != snapshot.ExecutionID {
		t.Fatalf("feedback execution ID = %q, want %q", feedback.ExecutionID, snapshot.ExecutionID)
	}
}

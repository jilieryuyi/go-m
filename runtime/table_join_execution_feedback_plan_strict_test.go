package runtime

import "testing"

func TestAnalyzeJoinExecutionFeedbackFromPlanRequiresExecutionIdentity(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{2}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	planFingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil {
		t.Fatal(err)
	}
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := TableExecutionStatsSnapshot{
		PlanFingerprint: planFingerprint,
		JoinOrderPlanFingerprint: joinFingerprint,
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"n0": {RowsOut: 2, RowsOutObserved: true}},
		NodeOperations: map[string]string{"n0": "Join"},
	}
	if _, _, err := AnalyzeJoinExecutionFeedbackFromPlan("plan", joinPlan, tablePlan, snapshot); err == nil {
		t.Fatal("expected missing execution identity to be rejected")
	}
}

func TestAnalyzeJoinExecutionFeedbackFromPlanRejectsFailedExecution(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{2}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	planFingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil {
		t.Fatal(err)
	}
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	base := TableExecutionStatsSnapshot{
		ExecutionID: "exec-failed",
		PlanFingerprint: planFingerprint,
		JoinOrderPlanFingerprint: joinFingerprint,
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"n0": {RowsOut: 2, RowsOutObserved: true}},
		NodeOperations: map[string]string{"n0": "Join"},
	}
	cases := []struct {
		name string
		mutate func(*TableExecutionStatsSnapshot)
	}{
		{name: "iterator error", mutate: func(s *TableExecutionStatsSnapshot) { s.NextErrors = 1 }},
		{name: "close error", mutate: func(s *TableExecutionStatsSnapshot) { s.CloseError = "close failed" }},
		{name: "not closed", mutate: func(s *TableExecutionStatsSnapshot) { s.Closed = false }},
		{name: "not completed", mutate: func(s *TableExecutionStatsSnapshot) { s.Completed = false }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			snapshot := base
			test.mutate(&snapshot)
			if _, _, err := AnalyzeJoinExecutionFeedbackFromPlan("plan", joinPlan, tablePlan, snapshot); err == nil {
				t.Fatal("expected invalid execution snapshot to be rejected")
			}
		})
	}
}

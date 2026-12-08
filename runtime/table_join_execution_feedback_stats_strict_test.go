package runtime

import "testing"

func TestJoinExecutionFeedbackFromStatsInPlanOrderRejectsIteratorErrors(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{3}}
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-with-error",
		Closed: true,
		Completed: true,
		NextErrors: 1,
		LastError: "iterator failed after partial output",
		Nodes: map[string]TableOperatorStats{
			"join-0": {RowsOut: 3, RowsOutObserved: true},
		},
		NodeOperations: map[string]string{"join-0": "Join"},
	}
	if _, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, snapshot, []string{"join-0"}); err == nil {
		t.Fatal("expected iterator failure snapshot to be rejected")
	}
}

func TestJoinExecutionFeedbackFromStatsInPlanOrderAcceptsCleanCompletedExecution(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{3}}
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-clean",
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{
			"join-0": {RowsOut: 3, RowsOutObserved: true},
		},
		NodeOperations: map[string]string{"join-0": "Join"},
	}
	feedback, err := JoinExecutionFeedbackFromStatsInPlanOrder("plan-1", plan, snapshot, []string{"join-0"})
	if err != nil {
		t.Fatal(err)
	}
	if feedback.ExecutionID != snapshot.ExecutionID {
		t.Fatalf("execution ID = %q, want %q", feedback.ExecutionID, snapshot.ExecutionID)
	}
}

package runtime

import "testing"

func TestJoinNodeIDsInExecutionOrderUsesStableBottomUpOrder(t *testing.T) {
	plan := TablePlanNode{
		ID: "n0",
		Operation: "Project",
		Children: []TablePlanNode{
			{
				ID: "n0.0",
				Operation: "Join",
				Children: []TablePlanNode{
					{ID: "n0.0.0", Operation: "Scan"},
					{ID: "n0.0.1", Operation: "Scan"},
				},
			},
			{
				ID: "n0.1",
				Operation: "Join",
				Children: []TablePlanNode{
					{ID: "n0.1.0", Operation: "Scan"},
					{ID: "n0.1.1", Operation: "Scan"},
				},
			},
		},
	}
	ids, err := JoinNodeIDsInExecutionOrder(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "n0.0" || ids[1] != "n0.1" {
		t.Fatalf("unexpected Join execution order: %v", ids)
	}
}

func TestJoinNodeIDsInExecutionOrderRejectsMissingAndDuplicateIDs(t *testing.T) {
	if _, err := JoinNodeIDsInExecutionOrder(TablePlanNode{Operation: "Join"}); err == nil {
		t.Fatal("expected missing Join node ID to fail")
	}
	duplicate := TablePlanNode{
		ID: "root",
		Operation: "Join",
		Children: []TablePlanNode{{ID: "root.0", Operation: "Join"}},
	}
	// IDs must be unique even when the duplicate occurs at different depths.
	duplicate.Children[0].ID = "root"
	if _, err := JoinNodeIDsInExecutionOrder(duplicate); err == nil {
		t.Fatal("expected duplicate Join node ID to fail")
	}
}

func TestJoinExecutionPlanFingerprintIsDeterministicAndContentSensitive(t *testing.T) {
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	joinPlan := JoinOrderPlan{
		RelationOrder: []int{0, 1},
		EstimatedRowsAfterStep: []uint64{12},
	}
	first, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	second, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || first != second {
		t.Fatalf("fingerprint is not deterministic: %q vs %q", first, second)
	}
	joinPlan.EstimatedRowsAfterStep[0]++
	third, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Fatal("fingerprint did not change with optimizer plan content")
	}
}

func TestAnalyzeJoinExecutionFeedbackFromPlan(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10, 5}}
	tablePlan := TablePlanNode{
		ID: "root",
		Operation: "Project",
		Children: []TablePlanNode{
			{ID: "root.0", Operation: "Join"},
			{ID: "root.1", Operation: "Join"},
		},
	}
	fingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil { t.Fatal(err) }
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil { t.Fatal(err) }
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-plan-test",
		PlanFingerprint: fingerprint,
		JoinOrderPlanFingerprint: joinFingerprint,
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{
			"root.0": {RowsOut: 8, RowsOutObserved: true},
			"root.1": {RowsOut: 4, RowsOutObserved: true},
		},
		NodeOperations: map[string]string{"root.0": "Join", "root.1": "Join"},
	}
	errors, summary, err := AnalyzeJoinExecutionFeedbackFromPlan("plan-fingerprint", joinPlan, tablePlan, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(errors) != 2 || summary.Steps != 2 {
		t.Fatalf("unexpected plan feedback analysis: errors=%+v summary=%+v", errors, summary)
	}
}


func TestAnalyzeJoinExecutionFeedbackForPlanUsesContentFingerprint(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{6}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	fingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil { t.Fatal(err) }
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil { t.Fatal(err) }
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-plan-test",
		PlanFingerprint: fingerprint,
		JoinOrderPlanFingerprint: joinFingerprint,
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"n0": {RowsOut: 7, RowsOutObserved: true}},
		NodeOperations: map[string]string{"n0": "Join"},
	}
	planID, errors, summary, err := AnalyzeJoinExecutionFeedbackForPlan(joinPlan, tablePlan, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		t.Fatal(err)
	}
	if planID != expected || len(errors) != 1 || summary.Steps != 1 {
		t.Fatalf("unexpected fingerprinted analysis: id=%q errors=%+v summary=%+v", planID, errors, summary)
	}
}


func TestAnalyzeJoinExecutionFeedbackFromPlanRejectsMismatchedSnapshotFingerprint(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{3}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-plan-test",
		PlanFingerprint: "different-plan",
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"n0": {RowsOut: 3, RowsOutObserved: true}},
		NodeOperations: map[string]string{"n0": "Join"},
	}
	if _, _, err := AnalyzeJoinExecutionFeedbackFromPlan("plan-id", joinPlan, tablePlan, snapshot); err == nil {
		t.Fatal("expected mismatched execution plan fingerprint to fail")
	}
}

func TestNewTableExecutionStatsCapturesPlanFingerprint(t *testing.T) {
	plan := TablePlanNode{
		ID: "root",
		Operation: "Join",
		Children: []TablePlanNode{{ID: "root.0", Operation: "Scan"}},
	}
	expected, err := TablePlanFingerprint(plan)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := newTableExecutionStats(plan).Snapshot()
	if snapshot.PlanFingerprint != expected {
		t.Fatalf("snapshot plan fingerprint = %q, want %q", snapshot.PlanFingerprint, expected)
	}
}


func TestAnalyzeJoinExecutionFeedbackFromPlanRejectsMismatchedOptimizerFingerprint(t *testing.T) {
	joinPlan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{3}}
	tablePlan := TablePlanNode{ID: "n0", Operation: "Join"}
	fingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil { t.Fatal(err) }
	snapshot := TableExecutionStatsSnapshot{
		ExecutionID: "exec-plan-test",
		PlanFingerprint: fingerprint,
		JoinOrderPlanFingerprint: "wrong-optimizer-plan",
		Closed: true,
		Completed: true,
		Nodes: map[string]TableOperatorStats{"n0": {RowsOut: 3, RowsOutObserved: true}},
		NodeOperations: map[string]string{"n0": "Join"},
	}
	if _, _, err := AnalyzeJoinExecutionFeedbackFromPlan("plan-id", joinPlan, tablePlan, snapshot); err == nil {
		t.Fatal("expected mismatched optimizer plan fingerprint to fail")
	}
}

func TestNewTableExecutionStatsAssignsDistinctExecutionIDs(t *testing.T) {
	plan := TablePlanNode{ID: "n0", Operation: "Scan"}
	first := newTableExecutionStats(plan).Snapshot()
	second := newTableExecutionStats(plan).Snapshot()
	if first.ExecutionID == "" || second.ExecutionID == "" || first.ExecutionID == second.ExecutionID {
		t.Fatalf("execution IDs must be non-empty and distinct: %q, %q", first.ExecutionID, second.ExecutionID)
	}
}

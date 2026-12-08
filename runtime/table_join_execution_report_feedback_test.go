package runtime

import "testing"

func validJoinExecutionReport() JoinExecutionReport {
	return JoinExecutionReport{
		PlanID: "plan-fingerprint",
		ExecutionID: "execution-1",
		RelationOrder: []int{2, 0, 1},
		Stages: []JoinExecutionStageReport{
			{
				Ordinal: 1, RelationIndex: 0, PredicateIndexes: []int{0},
				NodeID: "join-a", EstimatedRows: 8, ActualRows: 6,
				Operator: JoinOperatorFeedback{NodeID: "join-a", RowsOut: 6, RowsOutObserved: true},
			},
			{
				Ordinal: 2, RelationIndex: 1, PredicateIndexes: []int{1, 2},
				NodeID: "join-b", EstimatedRows: 4, ActualRows: 3,
				Operator: JoinOperatorFeedback{NodeID: "join-b", RowsOut: 3, RowsOutObserved: true},
			},
		},
		Summary: JoinCardinalitySummary{Steps: 2},
	}
}

func TestJoinExecutionFeedbackFromReportPreservesExecutionAndStageOrder(t *testing.T) {
	report := validJoinExecutionReport()
	feedback, err := JoinExecutionFeedbackFromReport(report)
	if err != nil {
		t.Fatal(err)
	}
	if feedback.PlanID != report.PlanID || feedback.ExecutionID != report.ExecutionID {
		t.Fatalf("feedback identity = (%q, %q), want (%q, %q)", feedback.PlanID, feedback.ExecutionID, report.PlanID, report.ExecutionID)
	}
	want := []uint64{6, 3}
	if len(feedback.ActualRowsAfterStep) != len(want) {
		t.Fatalf("actual rows = %v, want %v", feedback.ActualRowsAfterStep, want)
	}
	for i := range want {
		if feedback.ActualRowsAfterStep[i] != want[i] {
			t.Fatalf("actual rows = %v, want %v", feedback.ActualRowsAfterStep, want)
		}
	}
	report.Stages[0].ActualRows = 99
	if feedback.ActualRowsAfterStep[0] != 6 {
		t.Fatal("feedback aliases the source report")
	}
}

func TestJoinExecutionFeedbackFromReportRejectsInconsistentReports(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*JoinExecutionReport)
	}{
		{name: "missing plan identity", mutate: func(r *JoinExecutionReport) { r.PlanID = "" }},
		{name: "missing execution identity", mutate: func(r *JoinExecutionReport) { r.ExecutionID = "" }},
		{name: "missing relation order", mutate: func(r *JoinExecutionReport) { r.RelationOrder = []int{0} }},
		{name: "stage count mismatch", mutate: func(r *JoinExecutionReport) { r.Stages = r.Stages[:1] }},
		{name: "ordinal mismatch", mutate: func(r *JoinExecutionReport) { r.Stages[0].Ordinal = 2 }},
		{name: "relation mismatch", mutate: func(r *JoinExecutionReport) { r.Stages[0].RelationIndex = 1 }},
		{name: "node mismatch", mutate: func(r *JoinExecutionReport) { r.Stages[0].Operator.NodeID = "other" }},
		{name: "duplicate node", mutate: func(r *JoinExecutionReport) { r.Stages[1].NodeID = r.Stages[0].NodeID; r.Stages[1].Operator.NodeID = r.Stages[0].NodeID }},
		{name: "unobserved output", mutate: func(r *JoinExecutionReport) { r.Stages[0].Operator.RowsOutObserved = false }},
		{name: "output mismatch", mutate: func(r *JoinExecutionReport) { r.Stages[0].Operator.RowsOut++ }},
		{name: "missing predicate", mutate: func(r *JoinExecutionReport) { r.Stages[0].PredicateIndexes = nil }},
		{name: "negative predicate", mutate: func(r *JoinExecutionReport) { r.Stages[0].PredicateIndexes = []int{-1} }},
		{name: "duplicate predicate", mutate: func(r *JoinExecutionReport) { r.Stages[1].PredicateIndexes = []int{0} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := validJoinExecutionReport()
			test.mutate(&report)
			if _, err := JoinExecutionFeedbackFromReport(report); err == nil {
				t.Fatal("expected inconsistent report to be rejected")
			}
		})
	}
}

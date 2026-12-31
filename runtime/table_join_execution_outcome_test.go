package runtime

import (
	"math"
	"testing"
)

func outcomeTestReport(planID, executionID string, order []int, candidatePairs []uint64) JoinExecutionReport {
	report := JoinExecutionReport{
		PlanID: planID,
		ExecutionID: executionID,
		RelationOrder: append([]int(nil), order...),
		Stages: make([]JoinExecutionStageReport, len(order)-1),
	}
	for i := range report.Stages {
		nodeID := planID + "-join-" + string(rune('a'+i))
		report.Stages[i] = JoinExecutionStageReport{
			Ordinal: i+1,
			RelationIndex: order[i+1],
			PredicateIndexes: []int{i},
			NodeID: nodeID,
			ActualRows: uint64(i+1),
			Operator: JoinOperatorFeedback{
				NodeID: nodeID,
				RowsOut: uint64(i+1),
				RowsOutObserved: true,
				BuildRows: 10,
				ProbeRows: 20,
				CandidatePairs: candidatePairs[i],
				CandidatePairsObserved: true,
			},
		}
	}
	return report
}

func TestCompareJoinExecutionOutcomesClassifiesMeasuredWork(t *testing.T) {
	tests := []struct{
		name string
		baseline uint64
		candidate uint64
		classification string
		change int64
		changeDefined bool
	}{
		{name:"improvement", baseline:100, candidate:75, classification:"improvement", change:-25, changeDefined:true},
		{name:"regression", baseline:100, candidate:125, classification:"regression", change:25, changeDefined:true},
		{name:"neutral", baseline:100, candidate:100, classification:"neutral", change:0, changeDefined:true},
		{name:"small regression rounds up", baseline:3, candidate:4, classification:"regression", change:34, changeDefined:true},
		{name:"small improvement rounds down", baseline:3, candidate:2, classification:"improvement", change:-33, changeDefined:true},
		{name:"both zero", baseline:0, candidate:0, classification:"neutral", change:0, changeDefined:false},
		{name:"zero baseline", baseline:0, candidate:1, classification:"regression", change:0, changeDefined:false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			baseline := outcomeTestReport("baseline-plan", "baseline-exec", []int{0,1,2}, []uint64{test.baseline,0})
			candidate := outcomeTestReport("candidate-plan", "candidate-exec", []int{2,0,1}, []uint64{test.candidate,0})
			result, err := CompareJoinExecutionOutcomes(baseline, candidate)
			if err != nil { t.Fatal(err) }
			if result.Classification != test.classification || result.ChangePercent != test.change || result.ChangePercentDefined != test.changeDefined {
				t.Fatalf("comparison = %+v, want %s at %d%%", result, test.classification, test.change)
			}
			if result.Baseline.CandidatePairs != test.baseline || result.Candidate.CandidatePairs != test.candidate {
				t.Fatalf("measured work not retained: %+v", result)
			}
		})
	}
}

func TestJoinExecutionWorkFromReportRequiresCompleteCandidatePairTelemetry(t *testing.T) {
	report := outcomeTestReport("plan", "exec", []int{0,1,2}, []uint64{1,2})
	report.Stages[1].Operator.CandidatePairsObserved = false
	if _, err := JoinExecutionWorkFromReport(report); err == nil {
		t.Fatal("expected missing candidate-pair telemetry error")
	}
}

func TestCompareJoinExecutionOutcomesRejectsDifferentWorkloads(t *testing.T) {
	baseline := outcomeTestReport("baseline", "exec-a", []int{0,1,2}, []uint64{1,2})
	candidate := outcomeTestReport("candidate", "exec-b", []int{0,1,3}, []uint64{1,2})
	if _, err := CompareJoinExecutionOutcomes(baseline, candidate); err == nil {
		t.Fatal("expected relation-set mismatch")
	}
	candidate = outcomeTestReport("candidate", "exec-b", []int{0,1,2}, []uint64{1,2})
	candidate.Stages[1].PredicateIndexes = []int{7}
	if _, err := CompareJoinExecutionOutcomes(baseline, candidate); err == nil {
		t.Fatal("expected predicate-set mismatch")
	}
}

func TestJoinExecutionWorkRejectsCounterOverflow(t *testing.T) {
	report := outcomeTestReport("plan", "exec", []int{0,1,2}, []uint64{math.MaxUint64,1})
	if _, err := JoinExecutionWorkFromReport(report); err == nil {
		t.Fatal("expected candidate-pair total overflow")
	}
}

func TestCompareJoinExecutionOutcomesRequiresDistinctIdentities(t *testing.T) {
	baseline := outcomeTestReport("same-plan", "same-exec", []int{0,1}, []uint64{1})
	candidate := outcomeTestReport("same-plan", "same-exec", []int{0,1}, []uint64{2})
	if _, err := CompareJoinExecutionOutcomes(baseline, candidate); err == nil {
		t.Fatal("expected same plan and execution identities to be rejected")
	}
}


func TestDecideJoinExecutionOutcomeAppliesRollbackThresholds(t *testing.T) {
	tests := []struct {
		name string
		comparison JoinExecutionOutcomeComparison
		policy JoinExecutionOutcomePolicy
		accept bool
		rollback bool
	}{
		{name:"strong improvement", comparison:JoinExecutionOutcomeComparison{Classification:"improvement", ChangePercent:-20, ChangePercentDefined:true}, policy:JoinExecutionOutcomePolicy{MinImprovementPercent:10}, accept:true},
		{name:"weak improvement", comparison:JoinExecutionOutcomeComparison{Classification:"improvement", ChangePercent:-5, ChangePercentDefined:true}, policy:JoinExecutionOutcomePolicy{MinImprovementPercent:10}, accept:false, rollback:true},
		{name:"tolerated regression", comparison:JoinExecutionOutcomeComparison{Classification:"regression", ChangePercent:5, ChangePercentDefined:true}, policy:JoinExecutionOutcomePolicy{MaxRegressionPercent:5}, accept:true},
		{name:"excessive regression", comparison:JoinExecutionOutcomeComparison{Classification:"regression", ChangePercent:6, ChangePercentDefined:true}, policy:JoinExecutionOutcomePolicy{MaxRegressionPercent:5}, accept:false, rollback:true},
		{name:"zero baseline increase", comparison:JoinExecutionOutcomeComparison{Classification:"regression", ChangePercentDefined:false}, policy:JoinExecutionOutcomePolicy{}, accept:false, rollback:true},
		{name:"neutral", comparison:JoinExecutionOutcomeComparison{Classification:"neutral", ChangePercentDefined:true}, policy:JoinExecutionOutcomePolicy{}, accept:true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decision, err := DecideJoinExecutionOutcome(test.comparison, test.policy)
			if err != nil { t.Fatal(err) }
			if decision.AcceptCandidate != test.accept || decision.RollbackToBaseline != test.rollback || decision.Reason == "" {
				t.Fatalf("decision = %+v", decision)
			}
		})
	}
}

func TestDecideJoinExecutionOutcomeRejectsInvalidPolicyAndClassification(t *testing.T) {
	if _, err := DecideJoinExecutionOutcome(
		JoinExecutionOutcomeComparison{Classification:"neutral", ChangePercentDefined:true},
		JoinExecutionOutcomePolicy{MaxRegressionPercent:10001},
	); err == nil {
		t.Fatal("expected unreasonable threshold error")
	}
	if _, err := DecideJoinExecutionOutcome(
		JoinExecutionOutcomeComparison{Classification:"unknown", ChangePercentDefined:true},
		JoinExecutionOutcomePolicy{},
	); err == nil {
		t.Fatal("expected unknown classification error")
	}
}


func TestCompareJoinExecutionOutcomesRejectsInvalidRelationOrder(t *testing.T) {
	baseline := outcomeTestReport("baseline", "exec-a", []int{0,1,2}, []uint64{1,2})
	candidate := outcomeTestReport("candidate", "exec-b", []int{0,0,2}, []uint64{1,2})
	if _, err := CompareJoinExecutionOutcomes(baseline, candidate); err == nil {
		t.Fatal("expected duplicate relation identity to be rejected")
	}
}


func TestDecideJoinExecutionOutcomeRejectsInconsistentComparison(t *testing.T) {
	tests:=[]JoinExecutionOutcomeComparison{
		{Classification:"improvement",ChangePercent:5,ChangePercentDefined:true},
		{Classification:"regression",ChangePercent:-5,ChangePercentDefined:true},
		{Classification:"neutral",ChangePercent:1,ChangePercentDefined:true},
		{Classification:"neutral",ChangePercent:1,ChangePercentDefined:false},
		{Classification:"improvement",ChangePercent:-1<<63,ChangePercentDefined:true},
	}
	for _,comparison:=range tests {
		if _,err:=DecideJoinExecutionOutcome(comparison,JoinExecutionOutcomePolicy{});err==nil {
			t.Fatalf("expected inconsistent comparison to be rejected: %+v",comparison)
		}
	}
}

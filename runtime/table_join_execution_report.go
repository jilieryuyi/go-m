package runtime

import "fmt"

// JoinExecutionStageReport correlates one optimizer step with the exact
// logical Join node and its completed physical execution observations.
type JoinExecutionStageReport struct {
	Ordinal int
	RelationIndex int
	PredicateIndexes []int
	NodeID string
	EstimatedRows uint64
	ActualRows uint64
	CardinalityError JoinCardinalityError
	Operator JoinOperatorFeedback
}

// JoinExecutionReport is a detached, plan-identified summary of one successful
// builder-backed execution. It is suitable for optimizer feedback consumers;
// it does not mutate or automatically retrain the optimizer.
type JoinExecutionReport struct {
	PlanID string
	ExecutionID string
	RelationOrder []int
	UsedHeuristic bool
	Stages []JoinExecutionStageReport
	Summary JoinCardinalitySummary
}

// AnalyzeJoinExecutionReportForBuiltPlan validates the builder descriptor,
// logical plan, optimizer fingerprint, execution identity, and clean completion
// before returning per-stage estimate/actual comparisons and operator metrics.
func AnalyzeJoinExecutionReportForBuiltPlan(
	joinPlan JoinOrderPlan,
	tablePlan TablePlanNode,
	snapshot TableExecutionStatsSnapshot,
) (JoinExecutionReport, error) {
	planID, errorsByStep, summary, err := AnalyzeJoinExecutionFeedbackForBuiltPlan(joinPlan, tablePlan, snapshot)
	if err != nil {
		return JoinExecutionReport{}, err
	}
	if len(snapshot.JoinOrderExecutionSteps) != len(errorsByStep) ||
		len(snapshot.JoinOrderJoinNodeIDsInExecutionOrder) != len(errorsByStep) {
		return JoinExecutionReport{}, fmt.Errorf("built Join descriptor does not align with cardinality diagnostics")
	}

	report := JoinExecutionReport{
		PlanID: planID,
		ExecutionID: snapshot.ExecutionID,
		RelationOrder: append([]int(nil), joinPlan.RelationOrder...),
		UsedHeuristic: joinPlan.UsedHeuristic,
		Stages: make([]JoinExecutionStageReport, len(errorsByStep)),
		Summary: summary,
	}
	for i, cardinality := range errorsByStep {
		step := snapshot.JoinOrderExecutionSteps[i]
		nodeID := snapshot.JoinOrderJoinNodeIDsInExecutionOrder[i]
		nodeStats, exists := snapshot.Nodes[nodeID]
		if !exists || snapshot.NodeOperations[nodeID] != "Join" || !nodeStats.RowsOutObserved {
			return JoinExecutionReport{}, fmt.Errorf("Join execution stage %d has no exact completed node observation", i+1)
		}
		report.Stages[i] = JoinExecutionStageReport{
			Ordinal: step.Ordinal,
			RelationIndex: step.RelationIndex,
			PredicateIndexes: append([]int(nil), step.PredicateIndexes...),
			NodeID: nodeID,
			EstimatedRows: cardinality.EstimatedRows,
			ActualRows: nodeStats.RowsOut,
			CardinalityError: cardinality,
			Operator: JoinOperatorFeedback{
				NodeID: nodeID,
				BuildRows: nodeStats.BuildRows,
				RowsOut: nodeStats.RowsOut,
				RowsOutObserved: nodeStats.RowsOutObserved,
				ProbeRows: nodeStats.ProbeRows,
				CandidatePairs: nodeStats.CandidatePairs,
				CandidatePairsObserved: nodeStats.CandidatePairsObserved,
				Matches: nodeStats.Matches,
				UnmatchedLeft: nodeStats.UnmatchedLeft,
				UnmatchedRight: nodeStats.UnmatchedRight,
			},
		}
	}
	return report, nil
}

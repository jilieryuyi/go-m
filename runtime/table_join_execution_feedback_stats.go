package runtime

import (
	"fmt"
	"sort"
)

// JoinOperatorFeedback is the execution telemetry attributed to one logical
// Join plan node. RowsOut is counted at the iterator emission boundary and
// is not inferred from Matches because outer/semi/anti joins have different
// emission semantics.
type JoinOperatorFeedback struct {
	NodeID string
	BuildRows uint64
	RowsOut uint64
	RowsOutObserved bool
	ProbeRows uint64
	CandidatePairs uint64
	CandidatePairsObserved bool
	Matches uint64
	UnmatchedLeft uint64
	UnmatchedRight uint64
}

// JoinExecutionFeedbackFromStats converts an ExplainAnalyze snapshot into
// stable, node-attributed Join telemetry. Only exact logical Join node
// mappings are included; ambiguous aggregate operator totals are not assigned
// to arbitrary nodes.
func JoinExecutionFeedbackFromStats(planID string, snapshot TableExecutionStatsSnapshot) (JoinExecutionFeedback, []JoinOperatorFeedback, error) {
	if planID == "" {
		return JoinExecutionFeedback{}, nil, fmt.Errorf("join execution feedback requires a non-empty plan ID")
	}
	ids := make([]string, 0, len(snapshot.Nodes))
	for id := range snapshot.Nodes {
		if snapshot.NodeOperations[id] == "Join" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	operators := make([]JoinOperatorFeedback, 0, len(ids))
	for _, id := range ids {
		stats := snapshot.Nodes[id]
		operators = append(operators, JoinOperatorFeedback{
			NodeID: id,
			BuildRows: stats.BuildRows,
			RowsOut: stats.RowsOut,
			RowsOutObserved: stats.RowsOutObserved,
			ProbeRows: stats.ProbeRows,
			CandidatePairs: stats.CandidatePairs,
			CandidatePairsObserved: stats.CandidatePairsObserved,
			Matches: stats.Matches,
			UnmatchedLeft: stats.UnmatchedLeft,
			UnmatchedRight: stats.UnmatchedRight,
		})
	}
	feedback, err := NewJoinExecutionFeedback(planID, nil)
	if err == nil && snapshot.ExecutionID != "" {
		feedback.ExecutionID = snapshot.ExecutionID
	}
	if err != nil {
		return JoinExecutionFeedback{}, nil, err
	}
	return feedback, operators, nil
}


// JoinExecutionFeedbackFromStatsInPlanOrder builds optimizer-stage cardinality
// observations from an explicit node-ID sequence. The caller must provide the
// logical Join node IDs in exactly the same order as plan.EstimatedRowsAfterStep;
// this function never guesses an order from sorted node identifiers.
func JoinExecutionFeedbackFromStatsInPlanOrder(planID string, plan JoinOrderPlan, snapshot TableExecutionStatsSnapshot, nodeIDsInPlanOrder []string) (JoinExecutionFeedback, error) {
	if planID == "" {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution feedback requires a non-empty plan ID")
	}
	if !snapshot.Closed || !snapshot.Completed || snapshot.CloseError != "" || snapshot.NextErrors != 0 {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution feedback requires a successfully completed execution snapshot without iterator or close errors")
	}
	if len(nodeIDsInPlanOrder) != len(plan.EstimatedRowsAfterStep) {
		return JoinExecutionFeedback{}, fmt.Errorf("join node mapping length %d does not match plan steps %d", len(nodeIDsInPlanOrder), len(plan.EstimatedRowsAfterStep))
	}
	actual := make([]uint64, len(nodeIDsInPlanOrder))
	seen := make(map[string]struct{}, len(nodeIDsInPlanOrder))
	for i, id := range nodeIDsInPlanOrder {
		if id == "" {
			return JoinExecutionFeedback{}, fmt.Errorf("join node ID at step %d is empty", i)
		}
		if _, exists := seen[id]; exists {
			return JoinExecutionFeedback{}, fmt.Errorf("join node ID %q is repeated", id)
		}
		seen[id] = struct{}{}
		if snapshot.NodeOperations[id] != "Join" {
			return JoinExecutionFeedback{}, fmt.Errorf("node %q at step %d is not an attributed Join node", id, i)
		}
		stats, exists := snapshot.Nodes[id]
		if !exists || !stats.RowsOutObserved {
			return JoinExecutionFeedback{}, fmt.Errorf("Join node %q at step %d has no completed output cardinality observation", id, i)
		}
		actual[i] = stats.RowsOut
	}
	if snapshot.ExecutionID != "" {
		return NewJoinExecutionFeedbackForExecution(planID, snapshot.ExecutionID, actual)
	}
	return NewJoinExecutionFeedback(planID, actual)
}

// AnalyzeJoinExecutionFeedbackFromStats performs the explicit node mapping and
// cardinality comparison as one validated operation.
func AnalyzeJoinExecutionFeedbackFromStats(planID string, plan JoinOrderPlan, snapshot TableExecutionStatsSnapshot, nodeIDsInPlanOrder []string) ([]JoinCardinalityError, JoinCardinalitySummary, error) {
	feedback, err := JoinExecutionFeedbackFromStatsInPlanOrder(planID, plan, snapshot, nodeIDsInPlanOrder)
	if err != nil {
		return nil, JoinCardinalitySummary{}, err
	}
	return AnalyzeJoinExecutionFeedback(planID, plan, feedback)
}

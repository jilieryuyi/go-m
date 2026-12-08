package runtime

import "fmt"

// JoinExecutionFeedbackFromReport converts a validated, detached execution
// report into the compact cardinality feedback consumed by the Join optimizer.
// It validates stage identity and output observations rather than trusting
// parallel slices or inferring order from node IDs.
func JoinExecutionFeedbackFromReport(report JoinExecutionReport) (JoinExecutionFeedback, error) {
	if report.PlanID == "" {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution report requires a non-empty plan ID")
	}
	if report.ExecutionID == "" {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution report requires a non-empty execution ID")
	}
	if len(report.RelationOrder) < 2 {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution report requires at least two ordered relations")
	}
	if len(report.Stages) != len(report.RelationOrder)-1 {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution report has %d stages for %d ordered relations", len(report.Stages), len(report.RelationOrder))
	}

	actual := make([]uint64, len(report.Stages))
	seenNodes := make(map[string]struct{}, len(report.Stages))
	seenPredicates := make(map[int]struct{})
	for i, stage := range report.Stages {
		if stage.Ordinal != i+1 {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d has ordinal %d", i+1, stage.Ordinal)
		}
		if stage.RelationIndex != report.RelationOrder[i+1] {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d introduces relation %d; expected %d", i+1, stage.RelationIndex, report.RelationOrder[i+1])
		}
		if stage.NodeID == "" || stage.Operator.NodeID != stage.NodeID {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d has inconsistent Join node identity", i+1)
		}
		if _, exists := seenNodes[stage.NodeID]; exists {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report repeats Join node %q", stage.NodeID)
		}
		seenNodes[stage.NodeID] = struct{}{}
		if !stage.Operator.RowsOutObserved || stage.Operator.RowsOut != stage.ActualRows {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d has no consistent output cardinality observation", i+1)
		}
		if len(stage.PredicateIndexes) == 0 {
			return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d has no assigned predicates", i+1)
		}
		for _, predicateIndex := range stage.PredicateIndexes {
			if predicateIndex < 0 {
				return JoinExecutionFeedback{}, fmt.Errorf("join execution report stage %d has negative predicate index %d", i+1, predicateIndex)
			}
			if _, exists := seenPredicates[predicateIndex]; exists {
				return JoinExecutionFeedback{}, fmt.Errorf("join execution report repeats predicate index %d", predicateIndex)
			}
			seenPredicates[predicateIndex] = struct{}{}
		}
		actual[i] = stage.ActualRows
	}
	return NewJoinExecutionFeedbackForExecution(report.PlanID, report.ExecutionID, actual)
}

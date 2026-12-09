package runtime

import (
	"encoding/json"
	"fmt"
)

// BuildJoinOrderExplainReportWithFrontier runs the production Join optimizer
// once and combines its selected plan, stage-feedback diagnostics, and
// candidate-level frontier decisions in one versioned report. The legacy
// BuildJoinOrderExplainReport API remains schema version 1 and unchanged.
func BuildJoinOrderExplainReportWithFrontier(
	tablePlan TablePlanNode,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
	frontierLimit int,
) (JoinOrderExplainReport, error) {
	plan, frontier, err := OptimizeInnerJoinOrderWithFrontierExplain(
		relations, predicates, feedback, frontierLimit,
	)
	if err != nil {
		return JoinOrderExplainReport{}, fmt.Errorf("optimize Join order for unified explain: %w", err)
	}
	report, err := BuildJoinOrderExplainReport(
		tablePlan, relations, predicates, plan, feedback, policy,
	)
	if err != nil {
		return JoinOrderExplainReport{}, err
	}
	report.SchemaVersion = 2
	frontierCopy := frontier
	frontierCopy.Decisions = append([]JoinOrderFrontierDecision(nil), frontier.Decisions...)
	for i := range frontierCopy.Decisions {
		frontierCopy.Decisions[i].SubsetRelationIndexes = append([]int(nil), frontier.Decisions[i].SubsetRelationIndexes...)
	}
	frontierCopy.CandidateDecisions = append([]JoinOrderFrontierCandidateDecision(nil), frontier.CandidateDecisions...)
	for i := range frontierCopy.CandidateDecisions {
		frontierCopy.CandidateDecisions[i].RelationOrder = append([]int(nil), frontier.CandidateDecisions[i].RelationOrder...)
	}
	report.Frontier = &frontierCopy
	return report, nil
}

// ExplainJoinOrderWithFrontierJSON serializes the unified schema-v2 report.
func ExplainJoinOrderWithFrontierJSON(
	tablePlan TablePlanNode,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
	frontierLimit int,
) ([]byte, error) {
	report, err := BuildJoinOrderExplainReportWithFrontier(
		tablePlan, relations, predicates, feedback, policy, frontierLimit,
	)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(report, "", "  ")
}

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
	if frontier.Decisions != nil {
		frontierCopy.Decisions = make([]JoinOrderFrontierDecision, len(frontier.Decisions))
		copy(frontierCopy.Decisions, frontier.Decisions)
	}
	for i := range frontierCopy.Decisions {
		if frontier.Decisions[i].SubsetRelationIndexes != nil {
			frontierCopy.Decisions[i].SubsetRelationIndexes = append([]int{}, frontier.Decisions[i].SubsetRelationIndexes...)
		}
	}
	if frontier.CandidateDecisions != nil {
		frontierCopy.CandidateDecisions = make([]JoinOrderFrontierCandidateDecision, len(frontier.CandidateDecisions))
		copy(frontierCopy.CandidateDecisions, frontier.CandidateDecisions)
	}
	for i := range frontierCopy.CandidateDecisions {
		if frontier.CandidateDecisions[i].RelationOrder != nil {
			frontierCopy.CandidateDecisions[i].RelationOrder = append([]int{}, frontier.CandidateDecisions[i].RelationOrder...)
		}
		if frontier.CandidateDecisions[i].ParentRelationOrder != nil {
			frontierCopy.CandidateDecisions[i].ParentRelationOrder = append([]int{}, frontier.CandidateDecisions[i].ParentRelationOrder...)
		}
		if frontier.CandidateDecisions[i].PredicateIndexes != nil {
			frontierCopy.CandidateDecisions[i].PredicateIndexes = append([]int{}, frontier.CandidateDecisions[i].PredicateIndexes...)
		}
		copyAncestry := func(source []JoinOrderFrontierCandidateAncestryStep) []JoinOrderFrontierCandidateAncestryStep {
			if source == nil { return nil }
			out := make([]JoinOrderFrontierCandidateAncestryStep, len(source))
			copy(out, source)
			for j := range source {
				out[j].PredicateIndexes = append([]int(nil), source[j].PredicateIndexes...)
			}
			return out
		}
		frontierCopy.CandidateDecisions[i].ParentAncestry = copyAncestry(frontier.CandidateDecisions[i].ParentAncestry)
		frontierCopy.CandidateDecisions[i].DominatorAncestry = copyAncestry(frontier.CandidateDecisions[i].DominatorAncestry)
		if frontier.CandidateDecisions[i].DominatorRelationOrder != nil {
			frontierCopy.CandidateDecisions[i].DominatorRelationOrder = append([]int{}, frontier.CandidateDecisions[i].DominatorRelationOrder...)
		}
	}
	if frontier.SelectedLineage != nil {
		frontierCopy.SelectedLineage = make([]JoinOrderFrontierLineageStep, len(frontier.SelectedLineage))
		copy(frontierCopy.SelectedLineage, frontier.SelectedLineage)
	}
	for i := range frontierCopy.SelectedLineage {
		if frontier.SelectedLineage[i].PredicateIndexes != nil {
			frontierCopy.SelectedLineage[i].PredicateIndexes = append([]int{}, frontier.SelectedLineage[i].PredicateIndexes...)
		}
		if frontier.SelectedLineage[i].RelationOrder != nil {
			frontierCopy.SelectedLineage[i].RelationOrder = append([]int{}, frontier.SelectedLineage[i].RelationOrder...)
		}
	}
	report.Frontier = &frontierCopy
	graph := BuildJoinOrderFrontierDecisionGraph(frontierCopy)
	report.DecisionGraph = &graph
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

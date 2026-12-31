package runtime

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// JoinOrderExplainStage is the stable, machine-readable explanation for one
// left-deep Join transition. Missing optional optimizer metadata is represented
// by its zero value and is never inferred from unrelated stages.
type JoinOrderExplainStage struct {
	Ordinal int `json:"ordinal"`
	RelationIndex int `json:"relationIndex"`
	RelationName string `json:"relationName"`
	EstimatedRows uint64 `json:"estimatedRows"`
	CardinalityEvidence string `json:"cardinalityEvidence"`
	EvidenceCoverageBasisPoints uint16 `json:"evidenceCoverageBasisPoints"`
	Feedback *JoinOrderStageFeedbackDiagnostic `json:"feedback,omitempty"`
}

// JoinOrderExplainReport combines a detached logical table plan, optimizer
// decision, and feedback applicability projection under one schema version.
type JoinOrderExplainReport struct {
	SchemaVersion int `json:"schemaVersion"`
	TablePlanFingerprint string `json:"tablePlanFingerprint"`
	JoinPlanFingerprint string `json:"joinPlanFingerprint"`
	Plan TablePlanNode `json:"plan"`
	RelationOrder []int `json:"relationOrder"`
	EstimatedWork uint64 `json:"estimatedWork"`
	UsedHeuristic bool `json:"usedHeuristic"`
	FeedbackRejectedReason string `json:"feedbackRejectedReason,omitempty"`
	Stages []JoinOrderExplainStage `json:"stages"`
	FeedbackSummary JoinOrderStageFeedbackDiagnosticSummary `json:"feedbackSummary"`
	Frontier *JoinOrderFrontierExplainReport `json:"frontier,omitempty"`
	DecisionGraph *JoinOrderFrontierDecisionGraph `json:"decisionGraph,omitempty"`
}

// BuildJoinOrderExplainReport creates a detached explain projection for one
// explicit candidate plan. It never invokes or changes optimizer selection.
// Stage feedback is matched by exact logical prefix fingerprint.
func BuildJoinOrderExplainReport(
	tablePlan TablePlanNode,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	joinPlan JoinOrderPlan,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
) (JoinOrderExplainReport, error) {
	if len(relations) < 2 || len(joinPlan.RelationOrder) != len(relations) {
		return JoinOrderExplainReport{}, fmt.Errorf("Join explain requires a complete plan for at least two relations")
	}
	tableFingerprint, err := TablePlanFingerprint(tablePlan)
	if err != nil {
		return JoinOrderExplainReport{}, err
	}
	joinFingerprint, err := JoinExecutionPlanFingerprint(tablePlan, joinPlan)
	if err != nil {
		return JoinOrderExplainReport{}, err
	}
	diagnostics, summary, err := DiagnoseJoinOrderStageFeedbackForPlan(
		relations, predicates, joinPlan, feedback, policy,
	)
	if err != nil {
		return JoinOrderExplainReport{}, fmt.Errorf("diagnose Join explain feedback: %w", err)
	}
	byStage := make(map[int]JoinOrderStageFeedbackDiagnostic, len(diagnostics))
	for _, diagnostic := range diagnostics {
		if diagnostic.MatchedPlanStage >= 0 {
			if _, exists := byStage[diagnostic.MatchedPlanStage]; exists {
				return JoinOrderExplainReport{}, fmt.Errorf("multiple feedback records match Join explain stage %d", diagnostic.MatchedPlanStage)
			}
			byStage[diagnostic.MatchedPlanStage] = diagnostic
		}
	}
	stages := make([]JoinOrderExplainStage, len(relations)-1)
	for ordinal := range stages {
		relationIndex := joinPlan.RelationOrder[ordinal+1]
		if relationIndex < 0 || relationIndex >= len(relations) {
			return JoinOrderExplainReport{}, fmt.Errorf("Join explain relation index %d is out of range", relationIndex)
		}
		stage := JoinOrderExplainStage{
			Ordinal: ordinal+1,
			RelationIndex: relationIndex,
			RelationName: relations[relationIndex].Name,
		}
		if stage.RelationName == "" {
			return JoinOrderExplainReport{}, fmt.Errorf("Join explain relation %d has an empty name", relationIndex)
		}
		if ordinal < len(joinPlan.EstimatedRowsAfterStep) {
			stage.EstimatedRows = joinPlan.EstimatedRowsAfterStep[ordinal]
		}
		if ordinal < len(joinPlan.CardinalityEvidenceAfterStep) {
			stage.CardinalityEvidence = joinPlan.CardinalityEvidenceAfterStep[ordinal].String()
		}
		if ordinal < len(joinPlan.EvidenceCoverageBasisPointsAfterStep) {
			stage.EvidenceCoverageBasisPoints = joinPlan.EvidenceCoverageBasisPointsAfterStep[ordinal]
		}
		if diagnostic, exists := byStage[ordinal]; exists {
			copy := diagnostic
			stage.Feedback = &copy
		}
		stages[ordinal] = stage
	}
	return JoinOrderExplainReport{
		SchemaVersion: 1,
		TablePlanFingerprint: tableFingerprint,
		JoinPlanFingerprint: joinFingerprint,
		Plan: cloneTablePlanNode(tablePlan),
		RelationOrder: append([]int(nil), joinPlan.RelationOrder...),
		EstimatedWork: joinPlan.EstimatedWork,
		UsedHeuristic: joinPlan.UsedHeuristic,
		FeedbackRejectedReason: joinPlan.FeedbackRejectedReason,
		Stages: stages,
		FeedbackSummary: summary,
	}, nil
}

// ExplainJoinOrderJSON serializes the detached Join optimizer explanation.
func ExplainJoinOrderJSON(
	tablePlan TablePlanNode,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	joinPlan JoinOrderPlan,
	feedback []JoinOrderStageFeedback,
	policy JoinOrderStageFeedbackPolicy,
) ([]byte, error) {
	report, err := BuildJoinOrderExplainReport(tablePlan, relations, predicates, joinPlan, feedback, policy)
	if err != nil {
		return nil, err
	}
	// Keep the stage order explicit even if future report assembly changes.
	sort.Slice(report.Stages, func(i, j int) bool {
		return report.Stages[i].Ordinal < report.Stages[j].Ordinal
	})
	return json.MarshalIndent(report, "", "  ")
}

// JoinOrderExplainPolicyAt constructs a deterministic policy value for callers
// that already own a clock. It intentionally does not read wall-clock time.
func JoinOrderExplainPolicyAt(now time.Time, maxAge time.Duration) JoinOrderStageFeedbackPolicy {
	return JoinOrderStageFeedbackPolicy{Now: now, MaxAge: maxAge}
}

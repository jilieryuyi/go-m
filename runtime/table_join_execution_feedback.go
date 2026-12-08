package runtime

import "fmt"

// JoinExecutionFeedback is an immutable-by-contract snapshot of observed
// intermediate row counts for one optimizer plan. PlanID is supplied by the
// caller and must be stable across planning and execution of that plan.
type JoinExecutionFeedback struct {
	PlanID string
	ExecutionID string
	ActualRowsAfterStep []uint64
}

// NewJoinExecutionFeedback captures execution observations. It copies the
// input slice so later caller mutation cannot rewrite the feedback snapshot.
func NewJoinExecutionFeedback(planID string, actualRowsAfterStep []uint64) (JoinExecutionFeedback, error) {
	if planID == "" {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution feedback requires a non-empty plan ID")
	}
	return JoinExecutionFeedback{
		PlanID: planID,
		ActualRowsAfterStep: append([]uint64(nil), actualRowsAfterStep...),
	}, nil
}

// NewJoinExecutionFeedbackForExecution captures observations for one concrete
// iterator run. ExecutionID distinguishes repeated executions of the same
// logical/optimizer plan without conflating their measured cardinalities.
func NewJoinExecutionFeedbackForExecution(planID, executionID string, actualRowsAfterStep []uint64) (JoinExecutionFeedback, error) {
	if executionID == "" {
		return JoinExecutionFeedback{}, fmt.Errorf("join execution feedback requires a non-empty execution ID")
	}
	feedback, err := NewJoinExecutionFeedback(planID, actualRowsAfterStep)
	if err != nil {
		return JoinExecutionFeedback{}, err
	}
	feedback.ExecutionID = executionID
	return feedback, nil
}

// Clone returns an independent copy suitable for retaining across execution
// or diagnostics boundaries.
func (feedback JoinExecutionFeedback) Clone() JoinExecutionFeedback {
	return JoinExecutionFeedback{
		PlanID: feedback.PlanID,
		ExecutionID: feedback.ExecutionID,
		ActualRowsAfterStep: append([]uint64(nil), feedback.ActualRowsAfterStep...),
	}
}

// AnalyzeJoinExecutionFeedback rejects observations belonging to another plan
// before comparing per-step estimated and actual cardinalities.
func AnalyzeJoinExecutionFeedback(planID string, plan JoinOrderPlan, feedback JoinExecutionFeedback) ([]JoinCardinalityError, JoinCardinalitySummary, error) {
	if planID == "" {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("join cardinality analysis requires a non-empty plan ID")
	}
	if feedback.PlanID != planID {
		return nil, JoinCardinalitySummary{}, fmt.Errorf("join execution feedback plan ID mismatch: expected %q, got %q", planID, feedback.PlanID)
	}
	return AnalyzeJoinOrderCardinality(plan, feedback.ActualRowsAfterStep)
}

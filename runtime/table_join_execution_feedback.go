package runtime

import "fmt"

// JoinExecutionFeedback is an immutable-by-contract snapshot of observed
// intermediate row counts for one optimizer plan. PlanID is supplied by the
// caller and must be stable across planning and execution of that plan.
type JoinExecutionFeedback struct {
	PlanID string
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

// Clone returns an independent copy suitable for retaining across execution
// or diagnostics boundaries.
func (feedback JoinExecutionFeedback) Clone() JoinExecutionFeedback {
	return JoinExecutionFeedback{
		PlanID: feedback.PlanID,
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

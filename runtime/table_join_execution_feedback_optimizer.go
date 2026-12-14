package runtime

import (
	"fmt"
	"math/big"
	"sort"
)

// JoinRepositoryAdaptiveOptimizationResult explains the repository-backed
// feedback decision. The baseline is always retained for comparison; Plan is
// the selected plan and may be the baseline when evidence is unavailable or
// rejected.
type JoinRepositoryAdaptiveOptimizationResult struct {
	PlanID string
	BaselinePlan JoinOrderPlan
	Plan JoinOrderPlan
	Calibration JoinExecutionCalibration
	Retention JoinExecutionFeedbackRetentionResult
	Assessment JoinExecutionCalibrationAssessment
	FeedbackDiagnostics []JoinOrderStageFeedbackDiagnostic
	DiagnosticSummary JoinOrderStageFeedbackDiagnosticSummary
	AccuracyByStage map[string]JoinOrderStageAccuracy
	AppliedStageFeedbackCount int
	Reason string
}

// OptimizeInnerJoinOrderWithRepositoryFeedback runs the complete bounded
// feedback path for one exact table/optimizer plan identity: repository
// retention, calibration, stability assessment, stage projection, per-stage
// historical accuracy, freshness diagnostics, and adaptive re-optimization.
// Every rejection path fails closed to the ordinary baseline plan.
func OptimizeInnerJoinOrderWithRepositoryFeedback(
	repository JoinExecutionFeedbackRepository,
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	tablePlan TablePlanNode,
	baseline JoinOrderPlan,
	retentionPolicy JoinExecutionFeedbackRetentionPolicy,
	assessmentPolicy JoinExecutionCalibrationPolicy,
	applicationPolicy JoinExecutionCalibrationApplicationPolicy,
	freshnessPolicy JoinOrderStageFeedbackPolicy,
	adaptivePolicy JoinOrderAdaptiveFeedbackPolicy,
) (JoinRepositoryAdaptiveOptimizationResult, error) {
	result := JoinRepositoryAdaptiveOptimizationResult{
		BaselinePlan: baseline,
		Plan: baseline,
		AccuracyByStage: make(map[string]JoinOrderStageAccuracy),
	}
	if repository == nil {
		return result, fmt.Errorf("repository-backed adaptive Join optimization requires a repository")
	}
	if retentionPolicy.Now.IsZero() || freshnessPolicy.Now.IsZero() ||
		!retentionPolicy.Now.Equal(freshnessPolicy.Now) {
		return result, fmt.Errorf("repository retention and feedback freshness must use the same explicit reference time")
	}
	if len(relations) < 2 || len(baseline.RelationOrder) != len(relations) {
		return result, fmt.Errorf("repository-backed adaptive Join optimization requires a complete multi-relation baseline plan")
	}
	planID, err := JoinExecutionPlanFingerprint(tablePlan, baseline)
	if err != nil {
		return result, err
	}
	result.PlanID = planID
	retained, err := repository.Retain(planID, retentionPolicy)
	if err != nil {
		return result, err
	}
	result.Retention = retained
	if len(retained.Retained) == 0 {
		result.Reason = "no retained execution feedback; baseline plan selected"
		result.Plan.FeedbackRejectedReason = result.Reason
		return result, nil
	}
	calibration, err := CalibrateJoinExecutionFeedback(retained.Retained)
	if err != nil {
		return result, err
	}
	result.Calibration = calibration
	assessment, err := AssessJoinExecutionCalibration(baseline, calibration, assessmentPolicy)
	if err != nil {
		return result, err
	}
	result.Assessment = assessment
	if !assessment.Accepted {
		result.Reason = assessment.Reason
		result.Plan.FeedbackRejectedReason = result.Reason
		return result, nil
	}
	stageFeedback, projectedAssessment, err := JoinOrderStageFeedbackFromCalibration(
		planID, relations, predicates, baseline, calibration,
		assessmentPolicy, applicationPolicy,
	)
	if err != nil {
		return result, err
	}
	result.Assessment = projectedAssessment
	if !projectedAssessment.Accepted || len(stageFeedback) == 0 {
		result.Reason = projectedAssessment.Reason
		if result.Reason == "" {
			result.Reason = "calibration did not produce applicable stage feedback"
		}
		result.Plan.FeedbackRejectedReason = result.Reason
		return result, nil
	}
	result.AccuracyByStage, err = joinRepositoryStageAccuracy(
		baseline, stageFeedback, retained.Retained,
	)
	if err != nil {
		return result, err
	}
	diagnostics, summary, err := DiagnoseJoinOrderStageFeedbackForPlan(
		relations, predicates, baseline, stageFeedback, freshnessPolicy,
	)
	if err != nil {
		return result, err
	}
	result.FeedbackDiagnostics = diagnostics
	result.DiagnosticSummary = summary
	for i := range diagnostics {
		diagnostic := &diagnostics[i]
		if diagnostic.EffectiveWeightPercent == 0 || diagnostic.MatchedPlanStage < 0 ||
			diagnostic.MatchedPlanStage >= len(stageFeedback) {
			continue
		}
		accuracy, exists := result.AccuracyByStage[diagnostic.StageFingerprint]
		if !exists {
			diagnostic.RejectedByAccuracy = true
			continue
		}
		diagnostic.OptimizerWeightPercent = joinOrderAdaptiveConfidenceWeight(
			diagnostic.EffectiveWeightPercent, accuracy, adaptivePolicy,
		)
		if diagnostic.OptimizerWeightPercent == 0 {
			diagnostic.RejectedByAccuracy = true
			continue
		}
		result.AppliedStageFeedbackCount++
	}
	if result.AppliedStageFeedbackCount == 0 {
		result.Reason = "all retained stage feedback was rejected by freshness or weight gates"
		result.Plan.FeedbackRejectedReason = result.Reason
		return result, nil
	}
	selected, err := OptimizeInnerJoinOrderWithAdaptiveFeedback(
		relations, predicates, stageFeedback, result.AccuracyByStage,
		freshnessPolicy, adaptivePolicy,
	)
	if err != nil {
		return result, err
	}
	result.Plan = selected
	if !selected.FeedbackApplied {
		result.Reason = "adaptive optimizer selected baseline without applying feedback"
	} else {
		result.Reason = "repository feedback passed retention, calibration, accuracy, freshness, and work-regression gates"
	}
	return result, nil
}

// joinRepositoryStageAccuracy computes mean, median, p95, and maximum absolute
// relative error from each independent execution, not from the aggregate
// calibration median. This keeps the adaptive accuracy gate statistically
// distinct from the stability assessment.
func joinRepositoryStageAccuracy(
	plan JoinOrderPlan,
	stageFeedback []JoinOrderStageFeedback,
	samples []JoinExecutionFeedback,
) (map[string]JoinOrderStageAccuracy, error) {
	if len(plan.EstimatedRowsAfterStep) != len(stageFeedback) {
		return nil, fmt.Errorf("repository Join accuracy stage count does not match baseline plan")
	}
	errorsByStage := make([][]uint64, len(stageFeedback))
	for sampleIndex, sample := range samples {
		if len(sample.ActualRowsAfterStep) != len(errorsByStage) {
			return nil, fmt.Errorf("repository Join accuracy sample %d has an inconsistent stage count", sampleIndex)
		}
		for stage, observed := range sample.ActualRowsAfterStep {
			estimated := plan.EstimatedRowsAfterStep[stage]
			difference := estimated
			if observed >= estimated {
				difference = observed - estimated
			} else {
				difference = estimated - observed
			}
			denominator := estimated
			if denominator == 0 {
				denominator = 1
			}
			numerator := new(big.Int).Mul(new(big.Int).SetUint64(difference), big.NewInt(100))
			divisor := new(big.Int).SetUint64(denominator)
			quotient, remainder := new(big.Int), new(big.Int)
			quotient.QuoRem(numerator, divisor, remainder)
			if remainder.Sign() > 0 {
				quotient.Add(quotient, big.NewInt(1))
			}
			if !quotient.IsUint64() {
				errorsByStage[stage] = append(errorsByStage[stage], ^uint64(0))
			} else {
				errorsByStage[stage] = append(errorsByStage[stage], quotient.Uint64())
			}
		}
	}
	out := make(map[string]JoinOrderStageAccuracy, len(stageFeedback))
	for stage, feedback := range stageFeedback {
		values := errorsByStage[stage]
		if len(values) == 0 {
			return nil, fmt.Errorf("repository Join accuracy stage %d has no execution samples", stage+1)
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		total := new(big.Int)
		for _, value := range values {
			total.Add(total, new(big.Int).SetUint64(value))
		}
		mean := new(big.Int).Quo(total, big.NewInt(int64(len(values))))
		meanValue := ^uint64(0)
		if mean.IsUint64() {
			meanValue = mean.Uint64()
		}
		p50 := values[(len(values)-1)/2]
		p95Index := (95*len(values)+99)/100 - 1
		if p95Index < 0 {
			p95Index = 0
		}
		if p95Index >= len(values) {
			p95Index = len(values)-1
		}
		out[feedback.StageFingerprint] = JoinOrderStageAccuracy{
			SampleCount: len(values),
			MeanAbsoluteErrorPercent: meanValue,
			P50AbsoluteErrorPercent: p50,
			P95AbsoluteErrorPercent: values[p95Index],
			MaxAbsoluteErrorPercent: values[len(values)-1],
		}
	}
	return out, nil
}

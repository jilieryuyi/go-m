package runtime

import (
	"fmt"
	"math/big"
)

// JoinOrderStageAccuracy summarizes prior estimate quality for one exact
// stage fingerprint. Error is mean absolute relative error in percent.
type JoinOrderStageAccuracy struct {
	SampleCount int
	MeanAbsoluteErrorPercent uint64
	P50AbsoluteErrorPercent uint64
	P95AbsoluteErrorPercent uint64
	MaxAbsoluteErrorPercent uint64
}

// JoinOrderAdaptiveFeedbackPolicy controls accuracy gating and baseline
// regression protection. Accuracy evidence is mandatory for every feedback
// item; absent evidence fails closed.
type JoinOrderAdaptiveFeedbackPolicy struct {
	MinAccuracySamples int
	MaxMeanAbsoluteErrorPercent uint64
	// MaxP95AbsoluteErrorPercent optionally rejects feedback when the
	// 95th-percentile historical stage error reaches this threshold. Zero
	// disables this additional gate for backward compatibility.
	MaxP95AbsoluteErrorPercent uint64
	MaxEstimatedWorkRegressionPercent uint64
}

// OptimizeInnerJoinOrderWithAdaptiveFeedback requires three independent gates:
// exact stage/statistics fingerprint matching, fresh observations, and adequate
// historical accuracy. It then compares the resulting plan against the
// no-feedback baseline and falls back if estimated work regresses beyond the
// caller's explicit tolerance.
func OptimizeInnerJoinOrderWithAdaptiveFeedback(
	relations []JoinOrderRelation,
	predicates []JoinOrderPredicate,
	feedback []JoinOrderStageFeedback,
	accuracyByStage map[string]JoinOrderStageAccuracy,
	freshness JoinOrderStageFeedbackPolicy,
	policy JoinOrderAdaptiveFeedbackPolicy,
) (JoinOrderPlan, error) {
	if policy.MinAccuracySamples <= 0 {
		return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback requires a positive accuracy sample threshold")
	}
	if policy.MaxMeanAbsoluteErrorPercent == 0 {
		return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback requires a positive maximum error threshold")
	}
	if policy.MaxEstimatedWorkRegressionPercent > 10000 {
		return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback work regression tolerance is unreasonable")
	}
	weighted := make([]JoinOrderStageFeedback, 0, len(feedback))
	seen := make(map[string]struct{}, len(feedback))
	for index, item := range feedback {
		if item.StageFingerprint == "" || item.SampleCount <= 0 || item.WeightPercent > 100 {
			return JoinOrderPlan{}, fmt.Errorf("invalid adaptive Join stage feedback at index %d", index)
		}
		if _, exists := seen[item.StageFingerprint]; exists {
			return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback repeats fingerprint %q", item.StageFingerprint)
		}
		seen[item.StageFingerprint] = struct{}{}
		accuracy, exists := accuracyByStage[item.StageFingerprint]
		if !exists || accuracy.SampleCount < policy.MinAccuracySamples {
			continue
		}
		if accuracy.MeanAbsoluteErrorPercent >= policy.MaxMeanAbsoluteErrorPercent {
			continue
		}
		if policy.MaxP95AbsoluteErrorPercent > 0 &&
			accuracy.P95AbsoluteErrorPercent >= policy.MaxP95AbsoluteErrorPercent {
			continue
		}
		remaining := policy.MaxMeanAbsoluteErrorPercent - accuracy.MeanAbsoluteErrorPercent
		numerator := new(big.Int).Mul(new(big.Int).SetUint64(item.WeightPercent), new(big.Int).SetUint64(remaining))
		numerator.Quo(numerator, new(big.Int).SetUint64(policy.MaxMeanAbsoluteErrorPercent))
		if !numerator.IsUint64() {
			return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback accuracy weight overflow at index %d", index)
		}
		item.WeightPercent = numerator.Uint64()
		if item.WeightPercent == 0 {
			continue
		}
		weighted = append(weighted, item)
	}
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		return JoinOrderPlan{}, err
	}
	candidate, err := OptimizeInnerJoinOrderWithFreshExecutionFeedback(relations, predicates, weighted, freshness)
	if err != nil {
		return JoinOrderPlan{}, err
	}
	limit := new(big.Int).Mul(new(big.Int).SetUint64(baseline.EstimatedWork), new(big.Int).SetUint64(100+policy.MaxEstimatedWorkRegressionPercent))
	limit.Quo(limit, big.NewInt(100))
	if new(big.Int).SetUint64(candidate.EstimatedWork).Cmp(limit) > 0 {
		baseline.FeedbackRejectedReason = fmt.Sprintf(
			"feedback plan estimated work %d exceeds baseline %d by more than %d%%",
			candidate.EstimatedWork, baseline.EstimatedWork, policy.MaxEstimatedWorkRegressionPercent,
		)
		return baseline, nil
	}
	return candidate, nil
}

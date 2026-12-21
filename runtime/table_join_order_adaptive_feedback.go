package runtime

import (
	"fmt"
	"math/big"
)

// JoinOrderStageAccuracy summarizes prior estimate quality for one exact
// stage fingerprint. Error is mean absolute relative error in percent.
type JoinOrderStageAccuracy struct {
	SampleCount                 int
	MeanAbsoluteErrorPercent    uint64
	P50AbsoluteErrorPercent     uint64
	P95AbsoluteErrorPercent     uint64
	MaxAbsoluteErrorPercent     uint64
}

// JoinOrderAdaptiveFeedbackPolicy controls accuracy gating and baseline
// regression protection. Accuracy evidence is mandatory for every feedback
// item; absent evidence fails closed.
type JoinOrderAdaptiveFeedbackPolicy struct {
	MinAccuracySamples                 int
	MaxMeanAbsoluteErrorPercent        uint64
	// MaxP95AbsoluteErrorPercent optionally rejects feedback when the
	// 95th-percentile historical stage error reaches this threshold. Zero
	// disables this additional gate for backward compatibility.
	MaxP95AbsoluteErrorPercent uint64
	// MaxMaximumAbsoluteErrorPercent optionally rejects a stage if any
	// retained execution exceeded this error percentage. Zero disables it.
	MaxMaximumAbsoluteErrorPercent uint64
	// TargetAccuracySamples optionally scales feedback weight by sample
	// coverage. Zero disables sample-count scaling.
	TargetAccuracySamples int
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
	if policy.TargetAccuracySamples < 0 {
		return JoinOrderPlan{}, fmt.Errorf("adaptive Join feedback target sample count cannot be negative")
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
		if !exists {
			continue
		}
		item.WeightPercent = joinOrderAdaptiveConfidenceWeight(item.WeightPercent, accuracy, policy)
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
	limit := new(big.Int).Mul(
		new(big.Int).SetUint64(baseline.EstimatedWork),
		new(big.Int).SetUint64(100+policy.MaxEstimatedWorkRegressionPercent),
	)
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

// joinOrderAdaptiveConfidenceWeight combines independent evidence dimensions.
// Each configured factor is in [0,1]; integer arithmetic rounds the resulting
// weight down so uncertainty can never increase feedback influence.
func joinOrderAdaptiveConfidenceWeight(
	baseWeight uint64,
	accuracy JoinOrderStageAccuracy,
	policy JoinOrderAdaptiveFeedbackPolicy,
) uint64 {
	if accuracy.SampleCount < policy.MinAccuracySamples ||
		accuracy.MeanAbsoluteErrorPercent >= policy.MaxMeanAbsoluteErrorPercent {
		return 0
	}
	if policy.MaxP95AbsoluteErrorPercent > 0 &&
		accuracy.P95AbsoluteErrorPercent >= policy.MaxP95AbsoluteErrorPercent {
		return 0
	}
	if policy.MaxMaximumAbsoluteErrorPercent > 0 &&
		accuracy.MaxAbsoluteErrorPercent >= policy.MaxMaximumAbsoluteErrorPercent {
		return 0
	}
	numerator := new(big.Int).SetUint64(baseWeight)
	denominator := big.NewInt(1)
	applyFactor := func(remaining, limit uint64) {
		if limit == 0 {
			return
		}
		numerator.Mul(numerator, new(big.Int).SetUint64(remaining))
		denominator.Mul(denominator, new(big.Int).SetUint64(limit))
	}
	applyFactor(
		policy.MaxMeanAbsoluteErrorPercent-accuracy.MeanAbsoluteErrorPercent,
		policy.MaxMeanAbsoluteErrorPercent,
	)
	if policy.MaxP95AbsoluteErrorPercent > 0 {
		applyFactor(policy.MaxP95AbsoluteErrorPercent-accuracy.P95AbsoluteErrorPercent, policy.MaxP95AbsoluteErrorPercent)
	}
	if policy.MaxMaximumAbsoluteErrorPercent > 0 {
		applyFactor(policy.MaxMaximumAbsoluteErrorPercent-accuracy.MaxAbsoluteErrorPercent, policy.MaxMaximumAbsoluteErrorPercent)
	}
	if policy.TargetAccuracySamples > 0 {
		coverage := accuracy.SampleCount
		if coverage > policy.TargetAccuracySamples {
			coverage = policy.TargetAccuracySamples
		}
		applyFactor(uint64(coverage), uint64(policy.TargetAccuracySamples))
	}
	numerator.Quo(numerator, denominator)
	if !numerator.IsUint64() {
		return 0
	}
	return numerator.Uint64()
}

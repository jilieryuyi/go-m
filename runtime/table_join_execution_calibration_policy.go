package runtime

import (
	"fmt"
	"math/big"
	"time"
)

// JoinExecutionCalibrationPolicy controls when repeated execution observations
// are considered stable enough to be presented as optimizer cardinality evidence.
type JoinExecutionCalibrationPolicy struct {
	MinSamples int
	MaxRelativeSpreadPercent uint64
	// MaxMedianRelativeErrorPercent is an optional guardrail comparing the
	// observed median with the optimizer estimate. Zero disables this gate.
	// A large error is diagnostic by default, not proof of unreliable feedback.
	MaxMedianRelativeErrorPercent uint64
}

// JoinExecutionCalibrationProvenance identifies the exact execution evidence
// assessed by the policy. Execution IDs are detached and deterministically sorted.
type JoinExecutionCalibrationProvenance struct {
	PlanID string
	SampleCount int
	ExecutionIDs []string
	TimestampedSampleCount int
	OldestObservedAt time.Time
	LatestObservedAt time.Time
}

// JoinExecutionCalibrationAssessment records whether a calibration is suitable
// for an explicit optimizer integration. It is advisory and never mutates a
// JoinOrderPlan or base table statistics.
type JoinExecutionCalibrationAssessment struct {
	PlanID string
	SampleCount int
	Policy JoinExecutionCalibrationPolicy
	Provenance JoinExecutionCalibrationProvenance
	Accepted bool
	Reason string
	EstimatedRowsAfterStep []uint64
	ObservedMedianRowsAfterStep []uint64
	MinRowsAfterStep []uint64
	MaxRowsAfterStep []uint64
	RelativeSpreadPercent []uint64
	// MedianRelativeErrorPercent is abs(observed median - estimate) /
	// max(estimate, 1), rounded up to an integer percentage.
	MedianRelativeErrorPercent []uint64
}

// AssessJoinExecutionCalibration checks sample sufficiency and per-stage
// dispersion against a caller-supplied policy. Spread is (max-min)/max(median,1)
// expressed as an integer percentage rounded up, computed without overflow.
func AssessJoinExecutionCalibration(plan JoinOrderPlan, calibration JoinExecutionCalibration, policy JoinExecutionCalibrationPolicy) (JoinExecutionCalibrationAssessment, error) {
	if policy.MinSamples < 1 {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration policy minimum samples must be positive")
	}
	if policy.MaxRelativeSpreadPercent > 10000 {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration maximum spread percent must not exceed 10000")
	}
	if calibration.PlanID == "" {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration requires a plan identity")
	}
	stageCount := len(plan.EstimatedRowsAfterStep)
	if stageCount == 0 || len(calibration.MedianRowsAfterStep) != stageCount ||
		len(calibration.MinRowsAfterStep) != stageCount || len(calibration.MaxRowsAfterStep) != stageCount {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration stage count does not match optimizer plan")
	}
	if calibration.SampleCount <= 0 || calibration.SampleCount != len(calibration.ExecutionIDs) {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration sample count does not match execution identities")
	}
	if calibration.TimestampedSampleCount < 0 || calibration.TimestampedSampleCount > calibration.SampleCount {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration timestamped sample count is outside the sample count")
	}
	if calibration.OldestObservedAt.IsZero() != calibration.LatestObservedAt.IsZero() {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration timestamp bounds must either both be present or both be absent")
	}
	if calibration.TimestampedSampleCount == 0 &&
		(!calibration.OldestObservedAt.IsZero() || !calibration.LatestObservedAt.IsZero()) {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration has timestamp bounds but no timestamped samples")
	}
	if calibration.TimestampedSampleCount == calibration.SampleCount &&
		(calibration.OldestObservedAt.IsZero() || calibration.LatestObservedAt.IsZero()) {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration is missing timestamp bounds for fully timestamped samples")
	}
	if !calibration.OldestObservedAt.IsZero() &&
		calibration.LatestObservedAt.Before(calibration.OldestObservedAt) {
		return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration latest observation precedes its oldest observation")
	}
	seen := make(map[string]struct{}, len(calibration.ExecutionIDs))
	for _, id := range calibration.ExecutionIDs {
		if id == "" {
			return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration contains an empty execution identity")
		}
		if _, exists := seen[id]; exists {
			return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration repeats execution identity %q", id)
		}
		seen[id] = struct{}{}
	}
	out := JoinExecutionCalibrationAssessment{
		PlanID: calibration.PlanID,
		SampleCount: calibration.SampleCount,
		Policy: policy,
		Provenance: JoinExecutionCalibrationProvenance{
			PlanID: calibration.PlanID,
			SampleCount: calibration.SampleCount,
			ExecutionIDs: append([]string(nil), calibration.ExecutionIDs...),
			TimestampedSampleCount: calibration.TimestampedSampleCount,
			OldestObservedAt: calibration.OldestObservedAt,
			LatestObservedAt: calibration.LatestObservedAt,
		},
		EstimatedRowsAfterStep: append([]uint64(nil), plan.EstimatedRowsAfterStep...),
		ObservedMedianRowsAfterStep: append([]uint64(nil), calibration.MedianRowsAfterStep...),
		MinRowsAfterStep: append([]uint64(nil), calibration.MinRowsAfterStep...),
		MaxRowsAfterStep: append([]uint64(nil), calibration.MaxRowsAfterStep...),
		RelativeSpreadPercent: make([]uint64, stageCount),
		MedianRelativeErrorPercent: make([]uint64, stageCount),
	}
	if calibration.SampleCount < policy.MinSamples {
		out.Reason = fmt.Sprintf("insufficient independent executions: got %d, require %d", calibration.SampleCount, policy.MinSamples)
		return out, nil
	}
	for i := 0; i < stageCount; i++ {
		if calibration.MinRowsAfterStep[i] > calibration.MedianRowsAfterStep[i] ||
			calibration.MedianRowsAfterStep[i] > calibration.MaxRowsAfterStep[i] {
			return JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration stage %d has inconsistent min/median/max", i+1)
		}
		spread := calibration.MaxRowsAfterStep[i] - calibration.MinRowsAfterStep[i]
		denominator := calibration.MedianRowsAfterStep[i]
		if denominator == 0 { denominator = 1 }
		numerator := new(big.Int).Mul(new(big.Int).SetUint64(spread), big.NewInt(100))
		divisor := new(big.Int).SetUint64(denominator)
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(numerator, divisor, remainder)
		if remainder.Sign() > 0 { quotient.Add(quotient, big.NewInt(1)) }
		if !quotient.IsUint64() { out.RelativeSpreadPercent[i] = ^uint64(0) } else { out.RelativeSpreadPercent[i] = quotient.Uint64() }
		if out.RelativeSpreadPercent[i] > policy.MaxRelativeSpreadPercent {
			out.Reason = fmt.Sprintf("stage %d execution spread %d%% exceeds policy limit %d%%", i+1, out.RelativeSpreadPercent[i], policy.MaxRelativeSpreadPercent)
			return out, nil
		}

		estimate := plan.EstimatedRowsAfterStep[i]
		observed := calibration.MedianRowsAfterStep[i]
		errorRows := estimate
		if observed > estimate {
			errorRows = observed - estimate
		} else {
			errorRows = estimate - observed
		}
		errorDenominator := estimate
		if errorDenominator == 0 { errorDenominator = 1 }
		errorNumerator := new(big.Int).Mul(new(big.Int).SetUint64(errorRows), big.NewInt(100))
		errorDivisor := new(big.Int).SetUint64(errorDenominator)
		errorQuotient, errorRemainder := new(big.Int), new(big.Int)
		errorQuotient.QuoRem(errorNumerator, errorDivisor, errorRemainder)
		if errorRemainder.Sign() > 0 { errorQuotient.Add(errorQuotient, big.NewInt(1)) }
		if !errorQuotient.IsUint64() {
			out.MedianRelativeErrorPercent[i] = ^uint64(0)
		} else {
			out.MedianRelativeErrorPercent[i] = errorQuotient.Uint64()
		}
		if policy.MaxMedianRelativeErrorPercent > 0 &&
			out.MedianRelativeErrorPercent[i] > policy.MaxMedianRelativeErrorPercent {
			out.Reason = fmt.Sprintf("stage %d median estimate error %d%% exceeds policy limit %d%%", i+1, out.MedianRelativeErrorPercent[i], policy.MaxMedianRelativeErrorPercent)
			return out, nil
		}
	}
	out.Accepted = true
	out.Reason = "execution sample count and every stage spread satisfy the calibration policy"
	return out, nil
}

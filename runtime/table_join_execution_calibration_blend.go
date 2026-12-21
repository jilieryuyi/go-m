package runtime

import (
	"fmt"
	"math/big"
)

// JoinExecutionCalibrationApplicationPolicy bounds how strongly repeated
// execution observations influence a cardinality estimate. More independent
// samples increase the weight up to MaxObservedWeightPercent.
type JoinExecutionCalibrationApplicationPolicy struct {
	MaxObservedWeightPercent uint64
	WeightSampleCap int
}

// JoinCalibratedCardinality contains a detached, stage-aligned estimate. The
// blended value is advisory input for a cost model; it is not a new base-table
// statistic and does not mutate the source optimizer plan.
type JoinCalibratedCardinality struct {
	PlanID string
	SampleCount int
	ObservedWeightPercent uint64
	EstimatedRows []uint64
	ObservedMedianRows []uint64
	AdjustedRows []uint64
}

// BlendJoinExecutionCalibration validates plan identity and calibration
// stability, then blends each optimizer estimate with the observed median.
// The caller supplies the expected content fingerprint; this prevents feedback
// from a different logical/optimizer plan from being applied accidentally.
func BlendJoinExecutionCalibration(
	expectedPlanID string,
	plan JoinOrderPlan,
	calibration JoinExecutionCalibration,
	assessmentPolicy JoinExecutionCalibrationPolicy,
	applicationPolicy JoinExecutionCalibrationApplicationPolicy,
) (JoinCalibratedCardinality, JoinExecutionCalibrationAssessment, error) {
	if expectedPlanID == "" {
		return JoinCalibratedCardinality{}, JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration application requires an expected plan fingerprint")
	}
	if calibration.PlanID != expectedPlanID {
		return JoinCalibratedCardinality{}, JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration plan fingerprint mismatch: expected %q, got %q", expectedPlanID, calibration.PlanID)
	}
	if applicationPolicy.MaxObservedWeightPercent > 100 {
		return JoinCalibratedCardinality{}, JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration maximum observed weight must not exceed 100 percent")
	}
	if applicationPolicy.WeightSampleCap < 1 {
		return JoinCalibratedCardinality{}, JoinExecutionCalibrationAssessment{}, fmt.Errorf("Join calibration weight sample cap must be positive")
	}
	assessment, err := AssessJoinExecutionCalibration(plan, calibration, assessmentPolicy)
	if err != nil {
		return JoinCalibratedCardinality{}, JoinExecutionCalibrationAssessment{}, err
	}
	if !assessment.Accepted {
		return JoinCalibratedCardinality{}, assessment, nil
	}

	sampleWeight := calibration.SampleCount
	if sampleWeight > applicationPolicy.WeightSampleCap {
		sampleWeight = applicationPolicy.WeightSampleCap
	}
	weightNumerator := new(big.Int).Mul(
		new(big.Int).SetUint64(applicationPolicy.MaxObservedWeightPercent),
		big.NewInt(int64(sampleWeight)),
	)
	weightNumerator.Quo(weightNumerator, big.NewInt(int64(applicationPolicy.WeightSampleCap)))
	weight := weightNumerator.Uint64()

	result := JoinCalibratedCardinality{
		PlanID: expectedPlanID,
		SampleCount: calibration.SampleCount,
		ObservedWeightPercent: weight,
		EstimatedRows: append([]uint64(nil), plan.EstimatedRowsAfterStep...),
		ObservedMedianRows: append([]uint64(nil), calibration.MedianRowsAfterStep...),
		AdjustedRows: make([]uint64, len(plan.EstimatedRowsAfterStep)),
	}
	for i, estimated := range plan.EstimatedRowsAfterStep {
		observed := calibration.MedianRowsAfterStep[i]
		numerator := new(big.Int).Mul(new(big.Int).SetUint64(estimated), new(big.Int).SetUint64(100-weight))
		numerator.Add(numerator, new(big.Int).Mul(new(big.Int).SetUint64(observed), new(big.Int).SetUint64(weight)))
		numerator.Quo(numerator, big.NewInt(100))
		if !numerator.IsUint64() {
			return JoinCalibratedCardinality{}, assessment, fmt.Errorf("Join calibrated cardinality at stage %d exceeds uint64", i+1)
		}
		result.AdjustedRows[i] = numerator.Uint64()
	}
	return result, assessment, nil
}

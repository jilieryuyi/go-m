package runtime

import (
	"reflect"
	"testing"
)

func TestBlendJoinExecutionCalibrationUsesBoundedSampleWeight(t *testing.T) {
	plan := JoinOrderPlan{EstimatedRowsAfterStep: []uint64{100, 200}}
	calibration := JoinExecutionCalibration{
		PlanID: "fingerprint", SampleCount: 5,
		ExecutionIDs: []string{"e1", "e2", "e3", "e4", "e5"},
		MedianRowsAfterStep: []uint64{200, 100},
		MinRowsAfterStep: []uint64{190, 95},
		MaxRowsAfterStep: []uint64{210, 105},
	}
	got, assessment, err := BlendJoinExecutionCalibration("fingerprint", plan, calibration,
		JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 10},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 50, WeightSampleCap: 10})
	if err != nil { t.Fatal(err) }
	if !assessment.Accepted { t.Fatalf("assessment rejected: %+v", assessment) }
	if got.ObservedWeightPercent != 25 { t.Fatalf("weight=%d, want 25%%", got.ObservedWeightPercent) }
	if !reflect.DeepEqual(got.AdjustedRows, []uint64{125, 175}) {
		t.Fatalf("adjusted rows=%v, want [125 175]", got.AdjustedRows)
	}
	if !reflect.DeepEqual(plan.EstimatedRowsAfterStep, []uint64{100, 200}) {
		t.Fatalf("source plan mutated: %v", plan.EstimatedRowsAfterStep)
	}
}

func TestBlendJoinExecutionCalibrationRejectsPlanMismatch(t *testing.T) {
	_, _, err := BlendJoinExecutionCalibration("expected", JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10}},
		JoinExecutionCalibration{PlanID: "other"}, JoinExecutionCalibrationPolicy{MinSamples: 1},
		JoinExecutionCalibrationApplicationPolicy{WeightSampleCap: 1})
	if err == nil { t.Fatal("expected plan fingerprint mismatch") }
}

func TestBlendJoinExecutionCalibrationDoesNotApplyRejectedEvidence(t *testing.T) {
	calibration := JoinExecutionCalibration{
		PlanID: "p", SampleCount: 1, ExecutionIDs: []string{"e"},
		MedianRowsAfterStep: []uint64{100}, MinRowsAfterStep: []uint64{1}, MaxRowsAfterStep: []uint64{1000},
	}
	got, assessment, err := BlendJoinExecutionCalibration("p", JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10}},
		calibration, JoinExecutionCalibrationPolicy{MinSamples: 3, MaxRelativeSpreadPercent: 10},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 80, WeightSampleCap: 8})
	if err != nil { t.Fatal(err) }
	if assessment.Accepted { t.Fatal("insufficient sample unexpectedly accepted") }
	if got.PlanID != "" || len(got.AdjustedRows) != 0 {
		t.Fatalf("rejected evidence must not produce applied estimates: %+v", got)
	}
}

func TestBlendJoinExecutionCalibrationValidatesApplicationPolicy(t *testing.T) {
	calibration := JoinExecutionCalibration{
		PlanID: "p", SampleCount: 1, ExecutionIDs: []string{"e"},
		MedianRowsAfterStep: []uint64{10}, MinRowsAfterStep: []uint64{10}, MaxRowsAfterStep: []uint64{10},
	}
	tests := []struct{name string; policy JoinExecutionCalibrationApplicationPolicy}{
		{"weight above one hundred", JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 101, WeightSampleCap: 1}},
		{"zero sample cap", JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 50, WeightSampleCap: 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := BlendJoinExecutionCalibration("p", JoinOrderPlan{EstimatedRowsAfterStep: []uint64{10}},
				calibration, JoinExecutionCalibrationPolicy{MinSamples: 1, MaxRelativeSpreadPercent: 0}, test.policy)
			if err == nil { t.Fatal("expected invalid application policy") }
		})
	}
}

func TestBlendJoinExecutionCalibrationHandlesUint64Maximum(t *testing.T) {
	max := ^uint64(0)
	calibration := JoinExecutionCalibration{
		PlanID: "p", SampleCount: 2, ExecutionIDs: []string{"a", "b"},
		MedianRowsAfterStep: []uint64{max}, MinRowsAfterStep: []uint64{max}, MaxRowsAfterStep: []uint64{max},
	}
	got, _, err := BlendJoinExecutionCalibration("p", JoinOrderPlan{EstimatedRowsAfterStep: []uint64{max}},
		calibration, JoinExecutionCalibrationPolicy{MinSamples: 2, MaxRelativeSpreadPercent: 0},
		JoinExecutionCalibrationApplicationPolicy{MaxObservedWeightPercent: 100, WeightSampleCap: 2})
	if err != nil { t.Fatal(err) }
	if got.AdjustedRows[0] != max { t.Fatalf("adjusted=%d, want max uint64", got.AdjustedRows[0]) }
}

package runtime

import "testing"

func TestJoinOrderAdaptiveConfidenceWeightCombinesEvidence(t *testing.T) {
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:                  3,
		MaxMeanAbsoluteErrorPercent:         50,
		MaxP95AbsoluteErrorPercent:          100,
		MaxMaximumAbsoluteErrorPercent:      100,
		TargetAccuracySamples:               8,
	}
	accuracy := JoinOrderStageAccuracy{
		SampleCount:              4,
		MeanAbsoluteErrorPercent: 10,
		P95AbsoluteErrorPercent:  20,
		MaxAbsoluteErrorPercent:  40,
	}
	// 100 * 80/100 * 80/100 * 60/100 * 4/8 = 19.2,
	// rounded down to 19 so confidence weighting is conservative.
	if got := joinOrderAdaptiveConfidenceWeight(100, accuracy, policy); got != 19 {
		t.Fatalf("confidence weight=%d, want 19", got)
	}
}

func TestJoinOrderAdaptiveConfidenceWeightCapsSampleCoverage(t *testing.T) {
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:          2,
		MaxMeanAbsoluteErrorPercent: 100,
		TargetAccuracySamples:       4,
	}
	accuracy := JoinOrderStageAccuracy{
		SampleCount:              12,
		MeanAbsoluteErrorPercent: 0,
	}
	if got := joinOrderAdaptiveConfidenceWeight(80, accuracy, policy); got != 80 {
		t.Fatalf("weight with samples above target=%d, want 80", got)
	}
}

func TestJoinOrderAdaptiveConfidenceWeightFailsClosedOnDistribution(t *testing.T) {
	policy := JoinOrderAdaptiveFeedbackPolicy{
		MinAccuracySamples:              2,
		MaxMeanAbsoluteErrorPercent:     50,
		MaxP95AbsoluteErrorPercent:      80,
		MaxMaximumAbsoluteErrorPercent:  90,
	}
	tests := []struct {
		name     string
		accuracy JoinOrderStageAccuracy
	}{
		{"insufficient samples", JoinOrderStageAccuracy{SampleCount: 1}},
		{"mean threshold", JoinOrderStageAccuracy{SampleCount: 2, MeanAbsoluteErrorPercent: 50}},
		{"p95 threshold", JoinOrderStageAccuracy{SampleCount: 2, MeanAbsoluteErrorPercent: 10, P95AbsoluteErrorPercent: 80}},
		{"maximum threshold", JoinOrderStageAccuracy{SampleCount: 2, MeanAbsoluteErrorPercent: 10, P95AbsoluteErrorPercent: 20, MaxAbsoluteErrorPercent: 90}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderAdaptiveConfidenceWeight(100, test.accuracy, policy); got != 0 {
				t.Fatalf("weight=%d, want fail-closed zero", got)
			}
		})
	}
}

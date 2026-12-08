package runtime

import "testing"

func TestJoinOrderDPFrontierBudgetScalesWithFeedbackConfidence(t *testing.T) {
	tests := []struct {
		name     string
		feedback map[string]JoinOrderStageFeedback
		want     int
	}{
		{name: "no feedback preserves legacy budget", feedback: nil, want: 128},
		{name: "zero confidence uses exploration floor", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 0}}, want: 32},
		{name: "half confidence scales budget", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 50}}, want: 144},
		{name: "full confidence reaches ceiling", feedback: map[string]JoinOrderStageFeedback{"a": {WeightPercent: 100}}, want: 256},
		{name: "mean confidence across stages", feedback: map[string]JoinOrderStageFeedback{
			"a": {WeightPercent: 0}, "b": {WeightPercent: 100},
		}, want: 144},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := joinOrderDPFrontierBudget(test.feedback); got != test.want {
				t.Fatalf("frontier budget=%d, want %d", got, test.want)
			}
		})
	}
}

func TestJoinOrderDPFrontierBudgetClampsInvalidWeights(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"a": {WeightPercent: 200}}
	if got := joinOrderDPFrontierBudget(feedback); got != 256 {
		t.Fatalf("frontier budget=%d, want capped maximum 256", got)
	}
}

func TestJoinOrderDPFrontierBudgetIgnoresZeroWeightStagesInMean(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{
		"active": {WeightPercent: 100},
		"inactive-a": {WeightPercent: 0},
		"inactive-b": {WeightPercent: 0},
	}
	if got := joinOrderDPFrontierBudget(feedback); got != 256 {
		t.Fatalf("frontier budget=%d, want 256; zero-weight stages must not dilute active confidence", got)
	}
}

func TestJoinOrderDPFrontierBudgetAllZeroWeightStagesUseFloor(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{
		"a": {WeightPercent: 0},
		"b": {WeightPercent: 0},
	}
	if got := joinOrderDPFrontierBudget(feedback); got != 32 {
		t.Fatalf("frontier budget=%d, want low-confidence floor 32", got)
	}
}

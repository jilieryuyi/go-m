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

func TestJoinOrderDPFrontierBudgetForSubsetIgnoresUnmatchedFeedback(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"unmatched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{{work: 1}, {work: 2}, {work: 3}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 128 {
		t.Fatalf("unmatched feedback budget=%d, want legacy 128", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetScalesByMatchedCoverage(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"matched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{
		{feedbackApplied: true},
		{feedbackApplied: true},
		{},
		{},
	}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 192 {
		t.Fatalf("half-covered subset budget=%d, want 192", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetAllMatchedUsesGlobalBudget(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"matched": {WeightPercent: 100}}
	candidates := []joinOrderDPState{{feedbackApplied: true}, {feedbackApplied: true}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 256 {
		t.Fatalf("fully covered subset budget=%d, want 256", got)
	}
}

func TestJoinOrderDPFrontierBudgetForSubsetZeroWeightUsesFloorWhenMatched(t *testing.T) {
	feedback := map[string]JoinOrderStageFeedback{"zero": {WeightPercent: 0}}
	candidates := []joinOrderDPState{{feedbackApplied: true}, {}}
	if got := joinOrderDPFrontierBudgetForSubset(feedback, candidates); got != 80 {
		t.Fatalf("zero-weight matched subset budget=%d, want 80", got)
	}
}

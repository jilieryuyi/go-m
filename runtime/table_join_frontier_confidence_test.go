package runtime

import (
	"reflect"
	"testing"
)

func confidenceBudgetCandidates(bestIndex int) []joinOrderDPRankedState {
	candidates := make([]joinOrderDPRankedState, 10)
	for i := range candidates {
		confidence := uint16(1)
		if i == bestIndex {
			confidence = 0
		}
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: uint64(i * 10),
				order: []int{i, i + 1},
				confidenceLineage: confidence,
			},
			signature: string(rune('a' + i)),
		}
	}
	return candidates
}

func TestAdjustJoinOrderFrontierBudgetByConfidenceNearCutoff(t *testing.T) {
	got := adjustJoinOrderFrontierBudgetByConfidence(confidenceBudgetCandidates(4), 4)
	if got != 5 {
		t.Fatalf("near-cutoff confidence candidate budget = %d, want 5", got)
	}
}

func TestAdjustJoinOrderFrontierBudgetByConfidenceRemoteCandidate(t *testing.T) {
	got := adjustJoinOrderFrontierBudgetByConfidence(confidenceBudgetCandidates(9), 4)
	if got != 4 {
		t.Fatalf("remote confidence candidate budget = %d, want unchanged budget 4", got)
	}
}

func TestAdjustJoinOrderFrontierBudgetByConfidencePermutationInvariant(t *testing.T) {
	candidates := confidenceBudgetCandidates(4)
	want := adjustJoinOrderFrontierBudgetByConfidence(candidates, 4)
	permuted := append([]joinOrderDPRankedState(nil), candidates...)
	for left, right := 0, len(permuted)-1; left < right; left, right = left+1, right-1 {
		permuted[left], permuted[right] = permuted[right], permuted[left]
	}
	if got := adjustJoinOrderFrontierBudgetByConfidence(permuted, 4); got != want {
		t.Fatalf("permuted candidate budget = %d, want %d", got, want)
	}
}

func TestAdjustJoinOrderFrontierBudgetByConfidenceBounds(t *testing.T) {
	candidates := confidenceBudgetCandidates(4)
	for _, tc := range []struct {
		name string
		budget int
		count int
		want int
	}{
		{name: "zero budget", budget: 0, count: 10, want: 0},
		{name: "negative budget", budget: -1, count: 10, want: -1},
		{name: "all candidates fit", budget: 10, count: 10, want: 10},
		{name: "single candidate", budget: 1, count: 1, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := candidates
			if tc.count < len(input) {
				input = input[:tc.count]
			}
			if got := adjustJoinOrderFrontierBudgetByConfidence(input, tc.budget); got != tc.want {
				t.Fatalf("adjusted budget = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestAdjustJoinOrderFrontierBudgetByConfidenceDoesNotMutateInput(t *testing.T) {
	candidates := confidenceBudgetCandidates(4)
	before := append([]joinOrderDPRankedState(nil), candidates...)
	_ = adjustJoinOrderFrontierBudgetByConfidence(candidates, 4)
	if !reflect.DeepEqual(candidates, before) {
		t.Fatal("confidence budget adjustment mutated the caller's candidate slice")
	}
}

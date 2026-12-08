package runtime

import "testing"

func TestJoinOrderDPFrontierReservesUnmodifiedBaselinePath(t *testing.T) {
	candidates := make([]joinOrderDPState, 129)
	for i := range candidates {
		candidates[i] = joinOrderDPState{
			rows:            uint64(i + 1),
			work:            uint64(i + 1),
			feedbackApplied: true,
			order:           []int{0, 1, i + 2},
		}
	}
	candidates[len(candidates)-1].feedbackApplied = false
	frontier := retainJoinOrderDPFrontier(candidates, 128, true)
	if len(frontier) != 128 {
		t.Fatalf("frontier size=%d, want 128", len(frontier))
	}
	baselineFound := false
	for _, state := range frontier {
		if !state.feedbackApplied {
			baselineFound = true
			if !state.heuristic {
				t.Fatal("pruned frontier state must be marked heuristic")
			}
		}
	}
	if !baselineFound {
		t.Fatal("bounded feedback frontier discarded every unmodified baseline path")
	}
}

func TestJoinOrderDPFrontierWithoutFeedbackKeepsCheapestStates(t *testing.T) {
	candidates := make([]joinOrderDPState, 130)
	for i := range candidates {
		candidates[i] = joinOrderDPState{
			rows:  uint64(i + 1),
			work:  uint64(130 - i),
			order: []int{0, 1, i + 2},
		}
	}
	frontier := retainJoinOrderDPFrontier(candidates, 128, false)
	if len(frontier) != 128 {
		t.Fatalf("frontier size=%d, want 128", len(frontier))
	}
	for _, state := range frontier {
		if state.work > 128 {
			t.Fatalf("frontier retained non-cheapest state with work %d", state.work)
		}
	}
}

func TestJoinOrderDPStateSignatureSeparatesFeedbackLineage(t *testing.T) {
	baseline := joinOrderDPState{rows: 100, order: []int{0, 1}}
	feedback := baseline
	feedback.feedbackApplied = true
	if joinOrderStateSignature(baseline) == joinOrderStateSignature(feedback) {
		t.Fatal("baseline and feedback-adjusted states must not be deduplicated")
	}
}

package runtime

import "testing"

func TestJoinOrderDPFrontierUsesDeterministicSignatureTieBreak(t *testing.T) {
	left := joinOrderDPState{rows: 2, work: 10, order: []int{0, 1}}
	right := joinOrderDPState{rows: 10, work: 10, order: []int{0, 1}}
	for _, candidates := range [][]joinOrderDPState{
		{left, right},
		{right, left},
	} {
		frontier := retainJoinOrderDPFrontier(candidates, 1, false)
		if len(frontier) != 1 {
			t.Fatalf("frontier size=%d, want 1", len(frontier))
		}
		for _, state := range frontier {
			if state.rows != 10 {
				t.Fatalf("tie-break retained rows=%d, want deterministic signature winner rows=10", state.rows)
			}
		}
	}
}

func TestJoinOrderDPFrontierReservesCheapestBaselineLineage(t *testing.T) {
	candidates := []joinOrderDPState{
		{rows: 10, work: 1, feedbackApplied: true, order: []int{0, 1}},
		{rows: 20, work: 30, order: []int{1, 0}},
		{rows: 30, work: 20, order: []int{0, 2}},
		{rows: 40, work: 2, order: []int{2, 0}},
	}
	frontier := retainJoinOrderDPFrontier(candidates, 2, true)
	if len(frontier) != 2 {
		t.Fatalf("frontier size=%d, want 2", len(frontier))
	}
	baselineCount := 0
	for _, state := range frontier {
		if !state.feedbackApplied {
			baselineCount++
			if state.rows != 40 {
				t.Fatalf("reserved baseline rows=%d, want cheapest baseline rows=40", state.rows)
			}
		}
	}
	if baselineCount != 1 {
		t.Fatalf("baseline paths retained=%d, want exactly 1", baselineCount)
	}
}

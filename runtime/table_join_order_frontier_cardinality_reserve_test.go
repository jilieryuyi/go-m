package runtime

import "testing"

func TestJoinOrderFrontierCardinalityReserveProtectsCheaperContinuation(t *testing.T) {
	const limit = 4
	const nextBuildRows = uint64(100)
	candidates := make([]joinOrderDPRankedState, 40)
	for i := range candidates {
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: uint64(i + 1),
				rows: 1000,
				order: []int{i % 8, (i + 1) % 8},
			},
			signature: string(rune('a' + i)),
		}
	}
	// This prefix has a higher sunk cost, so ordinary Top-K drops it. Its
	// cardinality is sufficiently smaller that every continuation is cheaper.
	candidates[39].state.work = 100
	candidates[39].state.rows = 1
	candidates[39].signature = "low-cardinality"

	source := joinOrderFrontierCandidateSource{ranked: candidates}
	workOnly := retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, false, nil)
	if _, retained := workOnly["low-cardinality"]; retained {
		t.Fatal("fixture error: ordinary work-ranked Top-K unexpectedly retained low-cardinality path")
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, limit, false, nil)
	reserved, ok := got["low-cardinality"]
	if !ok {
		t.Fatal("cardinality-aware frontier dropped the low-cardinality continuation")
	}
	if !reserved.heuristic {
		t.Fatal("reserved candidate must be marked heuristic after frontier pruning")
	}

	continuationWork := func(state joinOrderDPState) uint64 {
		return state.work + state.rows*nextBuildRows
	}
	bestOrdinary := ^uint64(0)
	for _, state := range workOnly {
		if cost := continuationWork(state); cost < bestOrdinary {
			bestOrdinary = cost
		}
	}
	if gotCost := continuationWork(reserved); gotCost >= bestOrdinary {
		t.Fatalf("reserved continuation cost=%d, ordinary frontier best=%d; expected cardinality reserve to preserve the cheaper future path", gotCost, bestOrdinary)
	}
}

func TestJoinOrderFrontierCardinalityReservePreservesFeedbackBaseline(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 100, rows: 1, feedbackApplied: true, order: []int{0}}, signature: "feedback-small"},
		{state: joinOrderDPState{work: 1, rows: 100, feedbackApplied: true, order: []int{1}}, signature: "feedback-next"},
		{state: joinOrderDPState{work: 2, rows: 50, order: []int{2}}, signature: "baseline"},
		{state: joinOrderDPState{work: 30, rows: 500, order: []int{3}}, signature: "ordinary"},
		{state: joinOrderDPState{work: 40, rows: 600, order: []int{4}}, signature: "ordinary-2"},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 3, true, nil)
	if _, ok := got["baseline"]; !ok {
		t.Fatal("cardinality reservation displaced the non-feedback baseline")
	}
	if _, ok := got["feedback-small"]; !ok {
		t.Fatal("cardinality reservation did not preserve the smallest-row continuation")
	}
	if len(got) != 3 {
		t.Fatalf("frontier size=%d, want 3", len(got))
	}
}

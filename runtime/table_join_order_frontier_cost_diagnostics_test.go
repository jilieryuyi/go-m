package runtime

import "testing"

func TestJoinOrderFrontierCostDiagnosticsDistributionAndBoundary(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "d", state: joinOrderDPState{work: 100}},
		{signature: "b", state: joinOrderDPState{work: 20}},
		{signature: "a", state: joinOrderDPState{work: 10}},
		{signature: "c", state: joinOrderDPState{work: 50}},
	}
	diagnostics := new(joinOrderFrontierDiagnostics)
	recordJoinOrderFrontierCostDiagnostics(candidates, 2, 2, 0, diagnostics)
	if diagnostics.LargestCandidateWorkSpread != 90 {
		t.Fatalf("work spread=%d, want 90", diagnostics.LargestCandidateWorkSpread)
	}
	if diagnostics.LargestRetentionBoundaryGap != 30 {
		t.Fatalf("retention boundary gap=%d, want 30", diagnostics.LargestRetentionBoundaryGap)
	}
	if diagnostics.RetentionBoundaryGapEvents != 1 {
		t.Fatalf("boundary events=%d, want 1", diagnostics.RetentionBoundaryGapEvents)
	}

	// A second event with a smaller spread/gap must not erase the maxima.
	recordJoinOrderFrontierCostDiagnostics(candidates[1:], 1, 1, 0b0110, diagnostics)
	if diagnostics.LargestCandidateWorkSpread != 90 ||
		diagnostics.LargestRetentionBoundaryGap != 30 ||
		diagnostics.RetentionBoundaryGapEvents != 2 {
		t.Fatalf("unexpected aggregate diagnostics: %+v", diagnostics)
	}
}

func TestJoinOrderFrontierCostDiagnosticsBoundaryConditions(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "a", state: joinOrderDPState{work: 7}},
		{signature: "b", state: joinOrderDPState{work: 7}},
		{signature: "c", state: joinOrderDPState{work: 9}},
	}
	diagnostics := new(joinOrderFrontierDiagnostics)
	recordJoinOrderFrontierCostDiagnostics(candidates, 0, 0, 0, diagnostics)
	recordJoinOrderFrontierCostDiagnostics(candidates, len(candidates), len(candidates), 0, diagnostics)
	recordJoinOrderFrontierCostDiagnostics(candidates, len(candidates)+1, len(candidates)+1, 0, diagnostics)
	if diagnostics.RetentionBoundaryGapEvents != 0 ||
		diagnostics.LargestRetentionBoundaryGap != 0 {
		t.Fatalf("unexpected boundary gap for unbounded/empty retention boundary: %+v", diagnostics)
	}
	if diagnostics.LargestCandidateWorkSpread != 2 {
		t.Fatalf("work spread=%d, want 2", diagnostics.LargestCandidateWorkSpread)
	}
	recordJoinOrderFrontierCostDiagnostics(candidates, 1, 1, 0, nil)
}

// TestJoinOrderFrontierRetentionDecisionsKeepOneRowPerSubset pins the
// bookkeeping contract behind the Explain report: a subset bucket is
// re-examined whenever its population doubles, so the raw event log repeats
// subsets while the decision list must hold exactly one row per subset.
func TestJoinOrderFrontierRetentionDecisionsKeepOneRowPerSubset(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "a", state: joinOrderDPState{work: 10}},
		{signature: "b", state: joinOrderDPState{work: 20}},
		{signature: "c", state: joinOrderDPState{work: 50}},
		{signature: "d", state: joinOrderDPState{work: 100}},
	}
	diagnostics := new(joinOrderFrontierDiagnostics)
	recordJoinOrderFrontierCostDiagnostics(candidates, 2, 2, 0b0011, diagnostics)
	// Same subset, later pass: the stored decision is replaced, not appended.
	recordJoinOrderFrontierCostDiagnostics(candidates, 3, 3, 0b0011, diagnostics)
	// A different subset must be tracked separately.
	recordJoinOrderFrontierCostDiagnostics(candidates[1:], 1, 1, 0b0110, diagnostics)

	if len(diagnostics.RetentionEvents) != 3 {
		t.Fatalf("event log must preserve every observation, got %d", len(diagnostics.RetentionEvents))
	}
	if len(diagnostics.RetentionDecisions) != 2 {
		t.Fatalf("decisions must hold one row per subset, got %d", len(diagnostics.RetentionDecisions))
	}
	if diagnostics.RetentionDecisions[0].SubsetMask != 0b0011 ||
		diagnostics.RetentionDecisions[1].SubsetMask != 0b0110 {
		t.Fatalf("wrong subset decisions: %+v", diagnostics.RetentionDecisions)
	}
	if diagnostics.RetentionDecisions[0].CandidateCount != 4 ||
		diagnostics.RetentionDecisions[0].Budget != 3 {
		t.Fatalf("decision was not replaced by the later pass: %+v", diagnostics.RetentionDecisions[0])
	}
}

package runtime

import "testing"

func TestJoinOrderConfidenceLineageAffectsStateIdentity(t *testing.T) {
	base := joinOrderDPState{rows: 100, work: 200}
	heuristic := base
	heuristic.confidenceLineage = 1
	if joinOrderStateSignature(base) == joinOrderStateSignature(heuristic) {
		t.Fatal("states with different per-step confidence must have different signatures")
	}
	if joinOrderDPStateDominates(base, heuristic) || joinOrderDPStateDominates(heuristic, base) {
		t.Fatal("states with different confidence lineages must remain incomparable")
	}
}

func TestJoinOrderHistoryMaterializesPerStepConfidence(t *testing.T) {
	first := appendJoinOrderDPHistory(nil, 80, 20, 1.5, false, false)
	second := appendJoinOrderDPHistory(first, 12, 8, 2.0, true, true)
	rows, ndv, skew, skewExact, stepHeuristic := materializeJoinOrderDPHistory(second)
	if len(rows) != 2 || rows[0] != 80 || rows[1] != 12 {
		t.Fatalf("unexpected rows history: %v", rows)
	}
	if len(ndv) != 2 || ndv[0] != 20 || ndv[1] != 8 {
		t.Fatalf("unexpected NDV history: %v", ndv)
	}
	if len(skew) != 2 || skew[0] != 1.5 || skew[1] != 2.0 {
		t.Fatalf("unexpected skew history: %v", skew)
	}
	if len(skewExact) != 2 || skewExact[0] || !skewExact[1] {
		t.Fatalf("unexpected skew exactness history: %v", skewExact)
	}
	if len(stepHeuristic) != 2 || stepHeuristic[0] || !stepHeuristic[1] {
		t.Fatalf("unexpected confidence history: %v", stepHeuristic)
	}
}

package runtime

import "testing"

func TestJoinOrderEvidenceHistoryMaterializesInExecutionOrder(t *testing.T) {
	history := appendJoinOrderDPHistory(nil, 100, 10, 1, true, false, JoinCardinalityEvidenceExact)
	history = appendJoinOrderDPHistory(history, 40, 8, 2, false, true, JoinCardinalityEvidenceUnavailable)
	history = appendJoinOrderDPHistory(history, 20, 4, 1, false, true, JoinCardinalityEvidenceCompound)

	got := materializeJoinOrderEvidence(history)
	want := []JoinCardinalityEvidence{
		JoinCardinalityEvidenceExact,
		JoinCardinalityEvidenceUnavailable,
		JoinCardinalityEvidenceCompound,
	}
	if len(got) != len(want) {
		t.Fatalf("evidence length=%d, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("evidence[%d]=%s, want %s", i, got[i], want[i])
		}
	}
}

func TestJoinOrderEvidenceDefaultsPreserveLegacyHistoryCallers(t *testing.T) {
	exact := appendJoinOrderDPHistory(nil, 10, 2, 1, true, false)
	heuristic := appendJoinOrderDPHistory(exact, 5, 2, 1, false, true)
	got := materializeJoinOrderEvidence(heuristic)
	want := []JoinCardinalityEvidence{
		JoinCardinalityEvidenceExact,
		JoinCardinalityEvidenceEstimated,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("legacy evidence[%d]=%s, want %s", i, got[i], want[i])
		}
	}
}

func TestJoinOrderEvidenceParticipatesInStateIdentityAndDominance(t *testing.T) {
	base := joinOrderDPState{
		rows: 100, work: 200, order: []int{0, 1},
		distinct: map[string]uint64{"k": 10},
		confidenceLineage: 1,
		evidenceLineage: uint64(JoinCardinalityEvidenceEstimated),
	}
	otherEvidence := base
	otherEvidence.evidenceLineage = uint64(JoinCardinalityEvidenceUnavailable)
	if joinOrderStateSignature(base) == joinOrderStateSignature(otherEvidence) {
		t.Fatal("different evidence classes collapsed to one state signature")
	}
	summary := summarizeJoinOrderDPState(base, nil)
	otherSummary := summarizeJoinOrderDPState(otherEvidence, nil)
	if joinOrderDPStateDominatesSummarized(base, otherEvidence, summary, otherSummary) ||
		joinOrderDPStateDominatesSummarized(otherEvidence, base, otherSummary, summary) {
		t.Fatal("states with different evidence lineage must not dominate one another")
	}
}

func TestJoinCardinalityEvidenceStringIsStable(t *testing.T) {
	cases := []struct {
		value JoinCardinalityEvidence
		want string
	}{
		{JoinCardinalityEvidenceUnknown, "unknown"},
		{JoinCardinalityEvidenceExact, "exact"},
		{JoinCardinalityEvidenceEstimated, "estimated"},
		{JoinCardinalityEvidenceUnavailable, "unavailable"},
		{JoinCardinalityEvidenceFeedbackAdjusted, "feedback-adjusted"},
		{JoinCardinalityEvidenceCompound, "compound"},
	}
	for _, tc := range cases {
		if got := tc.value.String(); got != tc.want {
			t.Errorf("%d.String()=%q, want %q", tc.value, got, tc.want)
		}
	}
}

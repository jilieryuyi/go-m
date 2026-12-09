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
	summary := summarizeJoinOrderDPState(base)
	otherSummary := summarizeJoinOrderDPState(otherEvidence)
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
		{JoinCardinalityEvidenceCompoundFeedbackAdjusted, "compound-feedback-adjusted"},
	}
	for _, tc := range cases {
		if got := tc.value.String(); got != tc.want {
			t.Errorf("%d.String()=%q, want %q", tc.value, got, tc.want)
		}
	}
}


func TestJoinCardinalityEvidenceClassification(t *testing.T) {
	cases := []struct {
		name string
		heuristic bool
		predicates, factors int
		feedback, exactUnavailable, residualUnavailable bool
		want JoinCardinalityEvidence
	}{
		{name: "exact", want: JoinCardinalityEvidenceExact},
		{name: "estimated", heuristic: true, want: JoinCardinalityEvidenceEstimated},
		{name: "unavailable exact frequency", heuristic: true, exactUnavailable: true, want: JoinCardinalityEvidenceUnavailable},
		{name: "unavailable residual distribution", heuristic: true, residualUnavailable: true, want: JoinCardinalityEvidenceUnavailable},
		{name: "feedback", heuristic: true, feedback: true, want: JoinCardinalityEvidenceFeedbackAdjusted},
		{name: "compound predicate", heuristic: true, predicates: 2, want: JoinCardinalityEvidenceCompound},
		{name: "compound selectivity", heuristic: true, factors: 1, want: JoinCardinalityEvidenceCompound},
		{name: "compound with feedback", heuristic: true, predicates: 2, feedback: true, want: JoinCardinalityEvidenceCompoundFeedbackAdjusted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyJoinCardinalityEvidence(tc.heuristic, tc.predicates, tc.factors,
				tc.feedback, tc.exactUnavailable, tc.residualUnavailable)
			if got != tc.want {
				t.Fatalf("classification=%s, want %s", got, tc.want)
			}
		})
	}
}


func TestOptimizeInnerJoinOrderMaterializesCompoundEvidence(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "compound_left", Rows: 100, DistinctKeys: map[string]uint64{"a": 20, "b": 10}},
		{Name: "compound_right", Rows: 80, DistinctKeys: map[string]uint64{"x": 16, "y": 8}},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a", RightKey: "x"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "b", RightKey: "y"},
	}
	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize compound join: %v", err)
	}
	if len(plan.CardinalityEvidenceAfterStep) != 1 ||
		plan.CardinalityEvidenceAfterStep[0] != JoinCardinalityEvidenceCompound {
		t.Fatalf("compound plan evidence=%v, want [compound]", plan.CardinalityEvidenceAfterStep)
	}
}


func TestJoinOrderEvidenceCoverageHistoryMaterializesInExecutionOrder(t *testing.T) {
	history := appendJoinOrderDPHistoryWithCoverage(nil, 100, 10, 1, true, false, JoinCardinalityEvidenceExact, 10000)
	history = appendJoinOrderDPHistoryWithCoverage(history, 40, 8, 2, false, true, JoinCardinalityEvidenceUnavailable, 5000)
	history = appendJoinOrderDPHistoryWithCoverage(history, 20, 4, 1, false, true, JoinCardinalityEvidenceCompound, 0)
	got := materializeJoinOrderEvidenceCoverage(history)
	want := []uint16{10000, 5000, 0}
	if len(got) != len(want) {
		t.Fatalf("coverage lineage length=%d, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("coverage[%d]=%d, want %d", i, got[i], want[i])
		}
	}
}

func TestJoinOrderCoverageLineageParticipatesInStateIdentityAndDominance(t *testing.T) {
	base := joinOrderDPState{
		rows: 100, work: 200, order: []int{0, 1},
		distinct: map[string]uint64{"k": 10},
		confidenceLineage: 1,
		evidenceLineage: uint64(JoinCardinalityEvidenceEstimated),
		coverageLineage: string([]byte{0x13, 0x88}), // 50.00%
	}
	otherCoverage := base
	otherCoverage.coverageLineage = string([]byte{0x27, 0x10}) // 100.00%
	if joinOrderStateSignature(base) == joinOrderStateSignature(otherCoverage) {
		t.Fatal("different evidence coverage collapsed to one state signature")
	}
	if joinOrderDPStateDominates(base, otherCoverage) || joinOrderDPStateDominates(otherCoverage, base) {
		t.Fatal("states with different evidence coverage must not dominate one another")
	}
	baseSummary := summarizeJoinOrderDPState(base)
	otherSummary := summarizeJoinOrderDPState(otherCoverage)
	if joinOrderDPStateDominatesSummarized(base, otherCoverage, baseSummary, otherSummary) ||
		joinOrderDPStateDominatesSummarized(otherCoverage, base, otherSummary, baseSummary) {
		t.Fatal("summarized Pareto path ignored evidence coverage")
	}
	if joinOrderDPStateDominatesMeasured(base, otherCoverage, nil) ||
		joinOrderDPStateDominatesMeasured(otherCoverage, base, nil) {
		t.Fatal("measured Pareto path ignored evidence coverage")
	}
}

func TestJoinOrderTransitionEvidenceCoverageUsesConservativeInputMinimum(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "prior", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 5}}},
		{Name: "candidate", Rows: 10, KeyFrequencyByValue: map[string]map[string]uint64{"id": {"a": 7}}},
	}
	state := joinOrderDPState{rows: 10, order: []int{0}}
	got := joinOrderTransitionEvidenceCoverage(state, 1, []int{0},
		[]JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "id", RightKey: "id"}}, relations)
	if got != 5000 {
		t.Fatalf("coverage=%d bp, want 5000 bp (minimum of 50%% and 70%%)", got)
	}
}


func TestJoinOrderTransitionEvidenceCoverageDoesNotReuseJoinedBaseStatistics(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "prior_a", Rows: 10},
		{
			Name: "already_joined_b", Rows: 20,
			KeyFrequencyByValue: map[string]map[string]uint64{"next": {"x": 20}},
		},
		{
			Name: "candidate_c", Rows: 10,
			KeyFrequencyByValue: map[string]map[string]uint64{"next": {"x": 10}},
		},
	}
	state := joinOrderDPState{rows: 20, order: []int{0, 1}}
	got := joinOrderTransitionEvidenceCoverage(state, 2, []int{0},
		[]JoinOrderPredicate{{LeftRelation: 1, RightRelation: 2, LeftKey: "next", RightKey: "next"}}, relations)
	if got != 0 {
		t.Fatalf("coverage=%d bp, want 0: the intermediate has no propagated exact distribution", got)
	}
}

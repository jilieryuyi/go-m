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


func TestJoinOrderZeroWeightFeedbackDoesNotChangePlanLineage(t *testing.T) {
	relations := []JoinOrderRelation{
		{Name: "left", Rows: 100, DistinctKeys: map[string]uint64{"id": 100}},
		{Name: "right", Rows: 100, DistinctKeys: map[string]uint64{"id": 100}},
	}
	predicates := []JoinOrderPredicate{{
		LeftRelation: 0,
		RightRelation: 1,
		LeftKey: "id",
		RightKey: "id",
	}}
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize baseline: %v", err)
	}
	fingerprint, err := joinOrderStageFingerprint(relations, predicates, []int{0, 1})
	if err != nil {
		t.Fatalf("fingerprint stage: %v", err)
	}
	withZeroWeight, err := OptimizeInnerJoinOrderWithExecutionFeedback(relations, predicates, []JoinOrderStageFeedback{{
		StageFingerprint: fingerprint,
		SampleCount: 1,
		ObservedRows: 1,
		WeightPercent: 0,
	}})
	if err != nil {
		t.Fatalf("optimize with zero-weight feedback: %v", err)
	}
	if withZeroWeight.UsedHeuristic != baseline.UsedHeuristic {
		t.Fatalf("zero-weight feedback changed heuristic lineage: got %t, baseline %t",
			withZeroWeight.UsedHeuristic, baseline.UsedHeuristic)
	}
	if withZeroWeight.EstimatedWork != baseline.EstimatedWork ||
		len(withZeroWeight.RelationOrder) != len(baseline.RelationOrder) ||
		len(withZeroWeight.EstimatedRowsAfterStep) != len(baseline.EstimatedRowsAfterStep) {
		t.Fatalf("zero-weight feedback changed plan estimates: got %+v, baseline %+v", withZeroWeight, baseline)
	}
	for i := range baseline.RelationOrder {
		if withZeroWeight.RelationOrder[i] != baseline.RelationOrder[i] {
			t.Fatalf("zero-weight feedback changed relation order: got %v, baseline %v",
				withZeroWeight.RelationOrder, baseline.RelationOrder)
		}
	}
	for i := range baseline.EstimatedRowsAfterStep {
		if withZeroWeight.EstimatedRowsAfterStep[i] != baseline.EstimatedRowsAfterStep[i] {
			t.Fatalf("zero-weight feedback changed estimated rows: got %v, baseline %v",
				withZeroWeight.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
		}
	}
}

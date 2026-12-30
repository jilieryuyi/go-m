package runtime

import (
	"reflect"
	"testing"
)

// Predicate input order is an implementation detail. Reordering an equivalent
// predicate set must not change the selected relation order or its estimates.
func TestOptimizeInnerJoinOrderIsInvariantToPredicateInputOrder(t *testing.T) {
	relations, predicates := makeJoinOrderBenchmarkInput(9, true)
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize baseline: %v", err)
	}

	for shift := 1; shift < len(predicates); shift++ {
		reordered := make([]JoinOrderPredicate, len(predicates))
		for i := range predicates {
			reordered[i] = predicates[(i+shift)%len(predicates)]
		}
		plan, err := OptimizeInnerJoinOrder(relations, reordered)
		if err != nil {
			t.Fatalf("shift %d: optimize reordered predicates: %v", shift, err)
		}
		if !reflect.DeepEqual(plan.RelationOrder, baseline.RelationOrder) {
			t.Fatalf("shift %d changed relation order: got %v, want %v",
				shift, plan.RelationOrder, baseline.RelationOrder)
		}
		if !reflect.DeepEqual(plan.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
			t.Fatalf("shift %d changed row estimates: got %v, want %v",
				shift, plan.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
		}
		if !reflect.DeepEqual(plan.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep) {
			t.Fatalf("shift %d changed NDV estimates: got %v, want %v",
				shift, plan.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep)
		}
		if plan.EstimatedWork != baseline.EstimatedWork || plan.UsedHeuristic != baseline.UsedHeuristic {
			t.Fatalf("shift %d changed cost metadata: got work=%d heuristic=%t, want work=%d heuristic=%t",
				shift, plan.EstimatedWork, plan.UsedHeuristic, baseline.EstimatedWork, baseline.UsedHeuristic)
		}
	}
}

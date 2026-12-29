package runtime

import (
	"reflect"
	"testing"
)

// Relation indexes are local to the caller's Relations slice. Permuting that
// slice and consistently remapping predicate endpoints must preserve the
// logical plan after translating its indexes back to the original namespace.
func TestOptimizeInnerJoinOrderIsInvariantToRelationSlicePermutation(t *testing.T) {
	relations, predicates := makeJoinOrderBenchmarkInput(8, true)
	baseline, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize baseline: %v", err)
	}

	permutations := [][]int{
		{7, 6, 5, 4, 3, 2, 1, 0},
		{3, 4, 5, 6, 7, 0, 1, 2},
		{1, 3, 5, 7, 0, 2, 4, 6},
		{4, 0, 6, 2, 7, 3, 5, 1},
	}
	for permutationIndex, newToOld := range permutations {
		permutedRelations := make([]JoinOrderRelation, len(relations))
		oldToNew := make([]int, len(relations))
		for newIndex, oldIndex := range newToOld {
			permutedRelations[newIndex] = relations[oldIndex]
			oldToNew[oldIndex] = newIndex
		}

		permutedPredicates := make([]JoinOrderPredicate, len(predicates))
		for i, predicate := range predicates {
			predicate.LeftRelation = oldToNew[predicate.LeftRelation]
			predicate.RightRelation = oldToNew[predicate.RightRelation]
			permutedPredicates[i] = predicate
		}

		plan, err := OptimizeInnerJoinOrder(permutedRelations, permutedPredicates)
		if err != nil {
			t.Fatalf("permutation %d: optimize: %v", permutationIndex, err)
		}
		logicalOrder := make([]int, len(plan.RelationOrder))
		for i, newIndex := range plan.RelationOrder {
			logicalOrder[i] = newToOld[newIndex]
		}
		if !reflect.DeepEqual(logicalOrder, baseline.RelationOrder) {
			t.Fatalf("permutation %d changed logical order: got %v, want %v",
				permutationIndex, logicalOrder, baseline.RelationOrder)
		}
		if !reflect.DeepEqual(plan.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep) {
			t.Fatalf("permutation %d changed row estimates: got %v, want %v",
				permutationIndex, plan.EstimatedRowsAfterStep, baseline.EstimatedRowsAfterStep)
		}
		if !reflect.DeepEqual(plan.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep) {
			t.Fatalf("permutation %d changed NDV estimates: got %v, want %v",
				permutationIndex, plan.EstimatedJoinKeyDistinctAfterStep, baseline.EstimatedJoinKeyDistinctAfterStep)
		}
		if !reflect.DeepEqual(plan.EstimatedJoinSkewRatioAfterStep, baseline.EstimatedJoinSkewRatioAfterStep) {
			t.Fatalf("permutation %d changed skew estimates: got %v, want %v",
				permutationIndex, plan.EstimatedJoinSkewRatioAfterStep, baseline.EstimatedJoinSkewRatioAfterStep)
		}
		if plan.EstimatedWork != baseline.EstimatedWork || plan.UsedHeuristic != baseline.UsedHeuristic {
			t.Fatalf("permutation %d changed cost metadata: got work=%d heuristic=%t, want work=%d heuristic=%t",
				permutationIndex, plan.EstimatedWork, plan.UsedHeuristic, baseline.EstimatedWork, baseline.UsedHeuristic)
		}
	}
}

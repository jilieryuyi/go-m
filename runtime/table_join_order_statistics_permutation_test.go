package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderStatisticsProfilePermutationInvariance verifies that statistics
// attached to relation/key identities, rather than input slice positions,
// determine the selected plan under bounded frontier retention.
func TestJoinOrderStatisticsProfilePermutationInvariance(t *testing.T) {
	const relationCount = 8
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name:            fmt.Sprintf("stable_r%d", i),
			Rows:            uint64(900 + i*137),
			DistinctKeys:    make(map[string]uint64),
			MaxKeyFrequency: make(map[string]uint64),
		}
	}

	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2)
	for left := 0; left < relationCount; left++ {
		for right := left + 1; right < relationCount; right++ {
			key := fmt.Sprintf("stable_edge_%d_%d", left, right)
			leftNDV := uint64(17 + (left*19+right*7)%211)
			rightNDV := uint64(13 + (right*23+left*11)%197)
			relations[left].DistinctKeys[key] = minUint64(leftNDV, relations[left].Rows)
			relations[right].DistinctKeys[key] = minUint64(rightNDV, relations[right].Rows)
			relations[left].MaxKeyFrequency[key] = uint64(1 + (left*31+right*13)%((left+right+3)*7))
			relations[right].MaxKeyFrequency[key] = uint64(1 + (right*29+left*17)%((left+right+5)*6))
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: left, RightRelation: right,
				LeftKey: key, RightKey: key,
			})
		}
	}

	orderNames := func(plan JoinOrderPlan, input []JoinOrderRelation) []string {
		names := make([]string, len(plan.RelationOrder))
		for i, relationIndex := range plan.RelationOrder {
			if relationIndex < 0 || relationIndex >= len(input) {
				return nil
			}
			names[i] = input[relationIndex].Name
		}
		return names
	}

	capacities := []int{0, 1, 4, 16, 32, 64, 128}
	for _, capacity := range capacities {
		baseline, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
		if err != nil {
			t.Fatalf("capacity %d baseline: %v", capacity, err)
		}
		if len(baseline.RelationOrder) != relationCount {
			t.Fatalf("capacity %d baseline returned incomplete order %v", capacity, baseline.RelationOrder)
		}
		baselineNames := orderNames(baseline, relations)

		for shift := 1; shift < relationCount; shift++ {
			permutedRelations := make([]JoinOrderRelation, relationCount)
			oldToNew := make([]int, relationCount)
			for old := range relations {
				newIndex := (old*3 + shift) % relationCount
				permutedRelations[newIndex] = relations[old]
				oldToNew[old] = newIndex
			}
			permutedPredicates := make([]JoinOrderPredicate, len(predicates))
			for i, predicate := range predicates {
				predicate.LeftRelation = oldToNew[predicate.LeftRelation]
				predicate.RightRelation = oldToNew[predicate.RightRelation]
				permutedPredicates[i] = predicate
			}

			plan, err := optimizeInnerJoinOrderWithFrontierLimit(
				permutedRelations, permutedPredicates, nil, capacity,
			)
			if err != nil {
				t.Fatalf("capacity %d shift %d: %v", capacity, shift, err)
			}
			if len(plan.RelationOrder) != relationCount {
				t.Fatalf("capacity %d shift %d returned incomplete order %v",
					capacity, shift, plan.RelationOrder)
			}
			gotNames := orderNames(plan, permutedRelations)
			if plan.EstimatedWork != baseline.EstimatedWork ||
				plan.UsedHeuristic != baseline.UsedHeuristic ||
				fmt.Sprint(gotNames) != fmt.Sprint(baselineNames) {
				t.Fatalf("capacity %d shift %d changed plan under index permutation: "+
					"baseline work/order/heuristic=%d/%v/%t, got=%d/%v/%t",
					capacity, shift, baseline.EstimatedWork, baselineNames, baseline.UsedHeuristic,
					plan.EstimatedWork, gotNames, plan.UsedHeuristic)
			}
		}
	}
}

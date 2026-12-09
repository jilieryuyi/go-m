package runtime

import (
	"fmt"
	"testing"
)

// TestJoinOrderConfidenceRegretMatrix measures plan-cost regret and the
// confidence profile of the selected path together. Confidence is reported
// separately from work regret: it is evidence quality, not a substitute cost.
func TestJoinOrderConfidenceRegretMatrix(t *testing.T) {
	type edge struct{ left, right int }
	edges := []edge{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {0, 3}, {1, 4}}
	relations := make([]JoinOrderRelation, 6)
	for i := range relations {
		relations[i] = JoinOrderRelation{
			Name: fmt.Sprintf("confidence_r%d", i),
			Rows: uint64(700 + i*211),
			DistinctKeys: make(map[string]uint64),
		}
	}
	predicates := make([]JoinOrderPredicate, 0, len(edges))
	for i, edge := range edges {
		key := fmt.Sprintf("confidence_edge_%d", i)
		relations[edge.left].DistinctKeys[key] = uint64(17 + i*7)
		relations[edge.right].DistinctKeys[key] = uint64(19 + i*5)
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: edge.left, RightRelation: edge.right,
			LeftKey: key, RightKey: key,
		})
	}

	oracle, completeOrders, _, _ := exhaustiveJoinOrderOracle(relations, predicates)
	if len(oracle.order) != len(relations) || completeOrders == 0 {
		t.Fatalf("oracle did not enumerate a complete connected plan: order=%v complete=%d", oracle.order, completeOrders)
	}

	for _, capacity := range []int{1, 2, 4, 8, 16, 32, 64} {
		plan, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
		if err != nil {
			t.Fatalf("capacity %d: %v", capacity, err)
		}
		if len(plan.RelationOrder) != len(relations) {
			t.Fatalf("capacity %d returned incomplete order %v", capacity, plan.RelationOrder)
		}
		if len(plan.EstimatedCardinalityIsHeuristicAfterStep) != len(relations)-1 {
			t.Fatalf("capacity %d confidence lineage length=%d, want %d",
				capacity, len(plan.EstimatedCardinalityIsHeuristicAfterStep), len(relations)-1)
		}
		heuristicSteps := 0
		for _, heuristic := range plan.EstimatedCardinalityIsHeuristicAfterStep {
			if heuristic {
				heuristicSteps++
			}
		}
		if plan.EstimatedWork < oracle.work {
			t.Fatalf("capacity %d work %d below oracle %d", capacity, plan.EstimatedWork, oracle.work)
		}
		regret := plan.EstimatedWork - oracle.work

		// The same inputs and budget must produce the same confidence profile
		// and plan, not merely the same scalar work estimate.
		repeated, err := optimizeInnerJoinOrderWithFrontierLimit(relations, predicates, nil, capacity)
		if err != nil {
			t.Fatalf("capacity %d repeat: %v", capacity, err)
		}
		if fmt.Sprint(repeated.RelationOrder) != fmt.Sprint(plan.RelationOrder) ||
			fmt.Sprint(repeated.EstimatedCardinalityIsHeuristicAfterStep) != fmt.Sprint(plan.EstimatedCardinalityIsHeuristicAfterStep) ||
			repeated.EstimatedWork != plan.EstimatedWork {
			t.Fatalf("capacity %d is nondeterministic: first=%+v repeat=%+v", capacity, plan, repeated)
		}
		t.Logf("confidence_regret capacity=%d work=%d oracle_work=%d regret=%d heuristic_steps=%d total_steps=%d confidence_coverage_permille=%d used_heuristic=%t order=%v lineage=%v",
			capacity, plan.EstimatedWork, oracle.work, regret, heuristicSteps,
			len(plan.EstimatedCardinalityIsHeuristicAfterStep),
			(len(plan.EstimatedCardinalityIsHeuristicAfterStep)-heuristicSteps)*1000/len(plan.EstimatedCardinalityIsHeuristicAfterStep),
			plan.UsedHeuristic, plan.RelationOrder, plan.EstimatedCardinalityIsHeuristicAfterStep)
	}
}


func TestJoinOrderConfidenceLineageTracksExactFrequencyEvidence(t *testing.T) {
	build := func(withExactFrequencies bool) ([]JoinOrderRelation, []JoinOrderPredicate) {
		relations := make([]JoinOrderRelation, 4)
		for i := range relations {
			rows := uint64(600 + i*200)
			relations[i] = JoinOrderRelation{
				Name: fmt.Sprintf("evidence_r%d", i),
				Rows: rows,
				DistinctKeys: make(map[string]uint64),
				KeyFrequencyByValue: make(map[string]map[string]uint64),
			}
		}
		predicates := make([]JoinOrderPredicate, 0, 3)
		for i := 0; i < 3; i++ {
			key := fmt.Sprintf("evidence_edge_%d", i)
			relations[i].DistinctKeys[key] = 2
			relations[i+1].DistinctKeys[key] = 2
			if withExactFrequencies {
				for _, relationIndex := range []int{i, i + 1} {
					rows := relations[relationIndex].Rows
					relations[relationIndex].KeyFrequencyByValue[key] = map[string]uint64{
						"a": rows / 2,
						"b": rows - rows/2,
					}
				}
			}
			predicates = append(predicates, JoinOrderPredicate{
				LeftRelation: i, RightRelation: i + 1,
				LeftKey: key, RightKey: key,
			})
		}
		return relations, predicates
	}

	exactRelations, exactPredicates := build(true)
	exactPlan, err := OptimizeInnerJoinOrder(exactRelations, exactPredicates)
	if err != nil {
		t.Fatalf("complete exact-frequency fixture: %v", err)
	}
	if len(exactPlan.EstimatedCardinalityIsHeuristicAfterStep) != 3 {
		t.Fatalf("exact fixture returned malformed lineage: %+v", exactPlan.EstimatedCardinalityIsHeuristicAfterStep)
	}
	for step, heuristic := range exactPlan.EstimatedCardinalityIsHeuristicAfterStep {
		if heuristic {
			t.Fatalf("step %d marked heuristic despite complete exact frequency evidence: %+v",
				step, exactPlan.EstimatedCardinalityIsHeuristicAfterStep)
		}
	}

	heuristicRelations, heuristicPredicates := build(false)
	heuristicPlan, err := OptimizeInnerJoinOrder(heuristicRelations, heuristicPredicates)
	if err != nil {
		t.Fatalf("missing-frequency fixture: %v", err)
	}
	heuristicSteps := 0
	for _, heuristic := range heuristicPlan.EstimatedCardinalityIsHeuristicAfterStep {
		if heuristic {
			heuristicSteps++
		}
	}
	if heuristicSteps == 0 {
		t.Fatalf("missing exact frequency distributions produced no heuristic confidence markers: %+v",
			heuristicPlan.EstimatedCardinalityIsHeuristicAfterStep)
	}
}

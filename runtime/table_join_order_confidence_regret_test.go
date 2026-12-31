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
		// Every edge must connect the same equality class. Exactness is only
		// derivable for the join-key distribution itself, so a chain that keeps
		// changing the join key cannot carry the evidence across steps.
		const key = "evidence_key"
		for i := range relations {
			relations[i].DistinctKeys[key] = 2
			if withExactFrequencies {
				rows := relations[i].Rows
				relations[i].KeyFrequencyByValue[key] = map[string]uint64{
					"a": rows / 2,
					"b": rows - rows/2,
				}
			}
		}
		predicates := make([]JoinOrderPredicate, 0, 3)
		for i := 0; i < 3; i++ {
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


func TestJoinOrderConfidenceLineageTracksPartialFrequencyCoverage(t *testing.T) {
	relations := []JoinOrderRelation{
		{
			Name: "partial_r0", Rows: 100,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 50, "b": 50}},
		},
		{
			Name: "partial_r1", Rows: 120,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 60, "b": 60}},
		},
		{
			Name: "partial_r2", Rows: 140,
			DistinctKeys: map[string]uint64{"k": 2},
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 70, "b": 70}},
		},
		{
			Name: "partial_r3", Rows: 160,
			DistinctKeys: map[string]uint64{"k": 2},
			// k covers only 150 of 160 rows and must not be treated as exact.
			KeyFrequencyByValue: map[string]map[string]uint64{"k": {"a": 80, "b": 70}},
		},
	}
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "k", RightKey: "k"},
		{LeftRelation: 2, RightRelation: 3, LeftKey: "k", RightKey: "k"},
	}

	plan, err := OptimizeInnerJoinOrder(relations, predicates)
	if err != nil {
		t.Fatalf("optimize partial-coverage graph: %v", err)
	}
	if len(plan.EstimatedCardinalityIsHeuristicAfterStep) != len(relations)-1 {
		t.Fatalf("confidence lineage length=%d, want %d: %+v",
			len(plan.EstimatedCardinalityIsHeuristicAfterStep), len(relations)-1,
			plan.EstimatedCardinalityIsHeuristicAfterStep)
	}
	heuristicSteps, exactSteps := 0, 0
	for _, heuristic := range plan.EstimatedCardinalityIsHeuristicAfterStep {
		if heuristic {
			heuristicSteps++
		} else {
			exactSteps++
		}
	}
	if heuristicSteps == 0 || exactSteps == 0 {
		t.Fatalf("mixed evidence should preserve both exact and heuristic steps, got exact=%d heuristic=%d lineage=%v",
			exactSteps, heuristicSteps, plan.EstimatedCardinalityIsHeuristicAfterStep)
	}
	if len(plan.CardinalityEvidenceAfterStep) != len(relations)-1 {
		t.Fatalf("evidence lineage length=%d, want %d: %v",
			len(plan.CardinalityEvidenceAfterStep), len(relations)-1, plan.CardinalityEvidenceAfterStep)
	}
	evidenceExact, evidenceUnavailable := 0, 0
	for step, evidence := range plan.CardinalityEvidenceAfterStep {
		switch evidence {
		case JoinCardinalityEvidenceExact:
			evidenceExact++
		case JoinCardinalityEvidenceUnavailable:
			evidenceUnavailable++
		case JoinCardinalityEvidenceUnknown:
			t.Fatalf("step %d has unknown evidence class: %v", step, plan.CardinalityEvidenceAfterStep)
		}
	}
	if evidenceExact == 0 || evidenceUnavailable == 0 {
		t.Fatalf("partial evidence fixture should expose exact and unavailable classes, got %v",
			plan.CardinalityEvidenceAfterStep)
	}
	if !plan.UsedHeuristic {
		t.Fatalf("partial frequency coverage must mark the overall plan heuristic: %+v", plan)
	}
}

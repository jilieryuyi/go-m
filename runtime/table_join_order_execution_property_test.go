package runtime

import "testing"

// TestBuildJoinOrderExecutionStepsGeneratedStageAssignment checks every
// permutation of a small relation set against the definition of a left-deep
// execution stage: a predicate becomes executable when its later endpoint
// enters the accumulated prefix. Parallel and reverse-oriented predicates
// ensure that assignment does not collapse predicates by relation pair.
func TestBuildJoinOrderExecutionStepsGeneratedStageAssignment(t *testing.T) {
	const relationCount = 5
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: string(rune('A' + i))}
	}

	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "a_b", RightKey: "b_a"},
		{LeftRelation: 1, RightRelation: 0, LeftKey: "b_a2", RightKey: "a_b2"},
		{LeftRelation: 2, RightRelation: 0, LeftKey: "c_a", RightKey: "a_c"},
		{LeftRelation: 2, RightRelation: 1, LeftKey: "c_b", RightKey: "b_c"},
		{LeftRelation: 3, RightRelation: 1, LeftKey: "d_b", RightKey: "b_d"},
		{LeftRelation: 4, RightRelation: 3, LeftKey: "e_d", RightKey: "d_e"},
		{LeftRelation: 0, RightRelation: 4, LeftKey: "a_e", RightKey: "e_a"},
		{LeftRelation: 4, RightRelation: 2, LeftKey: "e_c", RightKey: "c_e"},
	}

	order := []int{0, 1, 2, 3, 4}
	permutations := 0
	var visit func(int)
	visit = func(position int) {
		if position == len(order) {
			permutations++
			plan := JoinOrderPlan{RelationOrder: append([]int(nil), order...)}
			steps, err := BuildJoinOrderExecutionSteps(relations, predicates, plan)
			if err != nil {
				t.Fatalf("order %v: %v", order, err)
			}
			if len(steps) != relationCount-1 {
				t.Fatalf("order %v produced %d steps, want %d", order, len(steps), relationCount-1)
			}

			positions := make([]int, relationCount)
			for ordinal, relation := range order {
				positions[relation] = ordinal
			}
			seen := make([]int, len(predicates))
			for stepIndex, step := range steps {
				if step.Ordinal != stepIndex+1 || step.RelationIndex != order[stepIndex+1] {
					t.Fatalf("order %v step %d has incorrect identity: %+v", order, stepIndex, step)
				}
				for _, predicateIndex := range step.PredicateIndexes {
					if predicateIndex < 0 || predicateIndex >= len(predicates) {
						t.Fatalf("order %v step %d contains invalid predicate index %d", order, stepIndex, predicateIndex)
					}
					seen[predicateIndex]++
					predicate := predicates[predicateIndex]
					wantStage := positions[predicate.LeftRelation]
					if positions[predicate.RightRelation] > wantStage {
						wantStage = positions[predicate.RightRelation]
					}
					if wantStage != stepIndex+1 {
						t.Fatalf("order %v assigned predicate %d to stage %d, want %d",
							order, predicateIndex, stepIndex+1, wantStage)
					}
				}
			}
			for predicateIndex, count := range seen {
				if count != 1 {
					t.Fatalf("order %v assigned predicate %d %d times, want exactly once", order, predicateIndex, count)
				}
			}
			return
		}
		for i := position; i < len(order); i++ {
			order[position], order[i] = order[i], order[position]
			visit(position + 1)
			order[position], order[i] = order[i], order[position]
		}
	}
	visit(0)
	if permutations != 120 {
		t.Fatalf("visited %d relation orders, want 120", permutations)
	}
}

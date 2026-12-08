package runtime

import "testing"

// TestBuildJoinOrderExecutionStepsGeneratedStageAssignment checks every
// permutation against the definition of a left-deep execution stage: a
// predicate becomes executable when its later endpoint enters the prefix.
// The complete relation graph makes every permutation a valid connected
// left-deep order; parallel and reverse-oriented predicates test multiplicity.
func TestBuildJoinOrderExecutionStepsGeneratedStageAssignment(t *testing.T) {
	const relationCount = 5
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: string(rune('A' + i))}
	}

	predicates := make([]JoinOrderPredicate, 0, relationCount*(relationCount-1)/2+1)
	for left := 0; left < relationCount; left++ {
		for right := left + 1; right < relationCount; right++ {
			predicate := JoinOrderPredicate{
				LeftRelation: left, RightRelation: right,
				LeftKey: string(rune('a'+left)) + "_" + string(rune('a'+right)),
				RightKey: string(rune('a'+right)) + "_" + string(rune('a'+left)),
			}
			if (left+right)%2 == 1 {
				predicate.LeftRelation, predicate.RightRelation = predicate.RightRelation, predicate.LeftRelation
				predicate.LeftKey, predicate.RightKey = predicate.RightKey, predicate.LeftKey
			}
			predicates = append(predicates, predicate)
		}
	}
	// Two distinct predicates connect the same pair in opposite orientations.
	predicates = append(predicates, JoinOrderPredicate{
		LeftRelation: 1, RightRelation: 0, LeftKey: "b_a_parallel", RightKey: "a_b_parallel",
	})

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

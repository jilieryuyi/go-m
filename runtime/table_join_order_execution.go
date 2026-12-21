package runtime

import "fmt"

// JoinOrderExecutionStep describes one left-deep logical build step. RelationIndex
// refers to the original input Relations slice; PredicateIndexes refer to the
// original predicate slice and are applied when their second endpoint enters
// the accumulated relation.
type JoinOrderExecutionStep struct {
	Ordinal int
	RelationIndex int
	PredicateIndexes []int
}

// BuildJoinOrderExecutionSteps validates an optimizer result and translates it
// into an immutable-by-convention sequence of left-deep construction steps.
// It does not execute joins: callers still need an executor capable of
// applying every predicate in a step with the corresponding key mappings.
func BuildJoinOrderExecutionSteps(relations []JoinOrderRelation, predicates []JoinOrderPredicate, plan JoinOrderPlan) ([]JoinOrderExecutionStep, error) {
	if len(relations) < 2 {
		return nil, fmt.Errorf("join execution requires at least two relations")
	}
	if len(plan.RelationOrder) != len(relations) {
		return nil, fmt.Errorf("join order contains %d relations; expected %d", len(plan.RelationOrder), len(relations))
	}
	position := make([]int, len(relations))
	for i := range position {
		position[i] = -1
	}
	for ordinal, relation := range plan.RelationOrder {
		if relation < 0 || relation >= len(relations) {
			return nil, fmt.Errorf("join order relation index %d is out of range", relation)
		}
		if position[relation] >= 0 {
			return nil, fmt.Errorf("join order contains duplicate relation index %d", relation)
		}
		position[relation] = ordinal
	}
	for i, relation := range relations {
		if relation.Name == "" {
			return nil, fmt.Errorf("relation %d has an empty name", i)
		}
		if position[i] < 0 {
			return nil, fmt.Errorf("join order omits relation %q", relation.Name)
		}
	}

	steps := make([]JoinOrderExecutionStep, len(relations)-1)
	for ordinal := 1; ordinal < len(relations); ordinal++ {
		steps[ordinal-1] = JoinOrderExecutionStep{
			Ordinal: ordinal,
			RelationIndex: plan.RelationOrder[ordinal],
			PredicateIndexes: make([]int, 0),
		}
	}
	seenPredicates := make([]bool, len(predicates))
	for predicateIndex, predicate := range predicates {
		if predicate.LeftRelation < 0 || predicate.LeftRelation >= len(relations) ||
			predicate.RightRelation < 0 || predicate.RightRelation >= len(relations) ||
			predicate.LeftRelation == predicate.RightRelation {
			return nil, fmt.Errorf("predicate %d has invalid relation indexes", predicateIndex)
		}
		if _, _, valid := joinOrderPredicateKeys(predicate); !valid {
			return nil, fmt.Errorf("predicate %d has invalid equality keys", predicateIndex)
		}
		leftPosition, rightPosition := position[predicate.LeftRelation], position[predicate.RightRelation]
		if leftPosition == rightPosition {
			return nil, fmt.Errorf("predicate %d does not connect distinct join stages", predicateIndex)
		}
		stage := leftPosition
		if rightPosition > stage {
			stage = rightPosition
		}
		if stage == 0 {
			return nil, fmt.Errorf("predicate %d cannot be assigned to an initial relation", predicateIndex)
		}
		steps[stage-1].PredicateIndexes = append(steps[stage-1].PredicateIndexes, predicateIndex)
		seenPredicates[predicateIndex] = true
	}
	for ordinal, step := range steps {
		if len(step.PredicateIndexes) == 0 {
			return nil, fmt.Errorf("relation %q at join step %d is disconnected from prior inputs",
				relations[step.RelationIndex].Name, ordinal+1)
		}
	}
	for predicateIndex, seen := range seenPredicates {
		if !seen {
			return nil, fmt.Errorf("predicate %d was not assigned to an execution step", predicateIndex)
		}
	}
	return steps, nil
}

package runtime

import "fmt"

// BuildInnerJoinPipeline consumes an optimizer order and constructs the
// corresponding lazy left-deep Table.JoinLazy pipeline. Input tables and
// relation metadata use the same original relation indexes.
//
// The current Table schema is name-addressed. To keep predicate references
// unambiguous across intermediate joins, this builder requires globally
// unique input column names. Residual predicates are rejected until the
// executor has an explicit residual-filter representation; selectivity
// estimates are never mistaken for executable predicates.
func BuildInnerJoinPipeline(tables []*Table, relations []JoinOrderRelation, predicates []JoinOrderPredicate, plan JoinOrderPlan) (*Table, error) {
	if len(tables) != len(relations) {
		return nil, fmt.Errorf("Join pipeline has %d tables for %d relation descriptors", len(tables), len(relations))
	}
	steps, err := BuildJoinOrderExecutionSteps(relations, predicates, plan)
	if err != nil {
		return nil, err
	}
	ownerByColumn := make(map[string]int)
	for relationIndex, table := range tables {
		if table == nil {
			return nil, fmt.Errorf("Join pipeline relation %d has a nil table", relationIndex)
		}
		for _, column := range table.Columns() {
			if prior, exists := ownerByColumn[column.Name]; exists {
				return nil, fmt.Errorf("Join pipeline column %q is ambiguous between relations %d and %d; rename input columns first",
					column.Name, prior, relationIndex)
			}
			ownerByColumn[column.Name] = relationIndex
		}
	}
	for index, predicate := range predicates {
		if predicate.ResidualSelectivityDenominator != 0 ||
			predicate.ResidualSelectivityNumerator != 0 ||
			predicate.ResidualKeyFrequencyByValue != nil {
			return nil, fmt.Errorf("Join pipeline predicate %d has a residual condition that is not executable by the equality-only pipeline", index)
		}
		leftKeys, rightKeys, valid := joinOrderPredicateKeys(predicate)
		if !valid {
			return nil, fmt.Errorf("Join pipeline predicate %d has invalid equality keys", index)
		}
		for _, key := range leftKeys {
			if owner, exists := ownerByColumn[key]; !exists || owner != predicate.LeftRelation {
				return nil, fmt.Errorf("Join pipeline predicate %d left key %q does not belong to relation %d", index, key, predicate.LeftRelation)
			}
		}
		for _, key := range rightKeys {
			if owner, exists := ownerByColumn[key]; !exists || owner != predicate.RightRelation {
				return nil, fmt.Errorf("Join pipeline predicate %d right key %q does not belong to relation %d", index, key, predicate.RightRelation)
			}
		}
	}

	order := plan.RelationOrder
	result := tables[order[0]]
	for _, step := range steps {
		leftKeys := make([]string, 0, len(step.PredicateIndexes))
		rightKeys := make([]string, 0, len(step.PredicateIndexes))
		for _, predicateIndex := range step.PredicateIndexes {
			predicate := predicates[predicateIndex]
			predicateLeft, predicateRight, _ := joinOrderPredicateKeys(predicate)
			if predicate.LeftRelation == step.RelationIndex {
				// The newly joined relation is the predicate's left side, so
				// the accumulated result supplies the predicate's right keys.
				leftKeys = append(leftKeys, predicateRight...)
				rightKeys = append(rightKeys, predicateLeft...)
			} else {
				// The newly joined relation is the predicate's right side.
				leftKeys = append(leftKeys, predicateLeft...)
				rightKeys = append(rightKeys, predicateRight...)
			}
		}
		next, joinErr := result.JoinLazy(tables[step.RelationIndex], leftKeys, rightKeys, JoinKindInner)
		if joinErr != nil {
			return nil, fmt.Errorf("build Join step %d (relation %q): %w",
				step.Ordinal, relations[step.RelationIndex].Name, joinErr)
		}
		result = next
	}
	joinNodeIDs, err := JoinNodeIDsInExecutionOrder(result.Plan())
	if err != nil {
		return nil, fmt.Errorf("map built Join pipeline nodes: %w", err)
	}
	descriptor, err := newJoinOrderExecutionDescriptor(plan, steps, joinNodeIDs)
	if err != nil {
		return nil, err
	}
	result.joinOrderExecution = cloneJoinOrderExecutionDescriptor(descriptor)
	return result, nil
}

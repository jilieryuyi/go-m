package runtime

import "fmt"

// listRemoveNullsValue creates a streaming null filter. The iterator advances
// only after a successful read, so transient consumer failures can be retried.
func listRemoveNullsValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.RemoveNulls: %w", ErrTypeMismatch)
	}
	if list.listGenerator == nil {
		items, err := list.ListWithContext(context)
		if err != nil { return Value{}, err }
		out := make([]Value, 0, len(items))
		for _, item := range items { if item.Kind() != KindNull { out = append(out, item) } }
		return ListValue(out...), nil
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.RemoveNulls: %w", err)
	}
	var sourceIndex int64
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			item, ok, nextErr := iterator.NextWithContext(callContext)
			if nextErr != nil {
				return Value{}, false, fmt.Errorf("List.RemoveNulls item %d: %w", sourceIndex, nextErr)
			}
			if !ok {
				return Value{}, false, nil
			}
			sourceIndex++
			if item.Kind() != KindNull {
				return item, true, nil
			}
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listSelectValue evaluates predicates only as output items are requested.
// A fetched source item remains pending until its predicate succeeds.
func listSelectValue(list, predicate Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Select: %w", ErrTypeMismatch)
	}
	if predicate.Kind() != KindFunction {
		return Value{}, fmt.Errorf("List.Select predicate: %w", ErrTypeMismatch)
	}
	if list.listGenerator == nil {
		iterator, err := NewListIterator(list, context)
		if err != nil { return Value{}, fmt.Errorf("List.Select: %w", err) }
		out := make([]Value, 0)
		for index := int64(0); ; index++ {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil { return Value{}, fmt.Errorf("List.Select item %d: %w", index, nextErr) }
			if !ok { break }
			result, callErr := invokeHostFunction(predicate, []Value{item}, context)
			if callErr != nil { return Value{}, fmt.Errorf("List.Select item %d: %w", index, callErr) }
			keep, valid := result.Logical()
			if !valid { return Value{}, fmt.Errorf("%w: List.Select predicate must return logical", ErrTypeMismatch) }
			if keep { out = append(out, item) }
		}
		return ListValue(out...), nil
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Select: %w", err)
	}
	var sourceIndex int64
	var pending Value
	var hasPending bool
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.Select item %d: %w", sourceIndex, nextErr)
				}
				if !ok {
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				sourceIndex++
			}
			result, callErr := invokeHostFunction(predicate, []Value{pending}, callContext)
			if callErr != nil {
				return Value{}, false, fmt.Errorf("List.Select item %d: %w", sourceIndex-1, callErr)
			}
			keep, valid := result.Logical()
			if !valid {
				return Value{}, false, fmt.Errorf("%w: List.Select predicate must return logical", ErrTypeMismatch)
			}
			item := pending
			pending = Value{}
			hasPending = false
			if keep {
				return item, true, nil
			}
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listDistinctValue performs stable, incremental de-duplication. It retains
// the current source item and comparison cursor across transient failures.
func listDistinctValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Distinct: %w", ErrTypeMismatch)
	}
	if list.listGenerator == nil {
		items, err := list.ListWithContext(context)
		if err != nil { return Value{}, err }
		out := make([]Value, 0, len(items))
		for index, item := range items {
			duplicate := false
			for _, existing := range out {
				equal, compareErr := valuesEqualWithContext(item, existing, context)
				if compareErr != nil { return Value{}, fmt.Errorf("List.Distinct item %d: %w", index, compareErr) }
				if equal { duplicate = true; break }
			}
			if !duplicate {
				snapshot, snapshotErr := snapshotDistinctValue(item, context)
				if snapshotErr != nil { return Value{}, fmt.Errorf("List.Distinct item %d: %w", index, snapshotErr) }
				out = append(out, snapshot)
			}
		}
		return ListValue(out...), nil
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Distinct: %w", err)
	}
	seen := make([]Value, 0)
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var compared int
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.Distinct item %d: %w", sourceIndex, nextErr)
				}
				if !ok {
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				compared = 0
				sourceIndex++
			}
			duplicate := false
			for compared < len(seen) {
				equal, compareErr := valuesEqualWithContext(pending, seen[compared], callContext)
				if compareErr != nil {
					return Value{}, false, fmt.Errorf("List.Distinct item %d comparison %d: %w", sourceIndex-1, compared, compareErr)
				}
				compared++
				if equal {
					duplicate = true
					break
				}
			}
			if duplicate {
				pending = Value{}
				hasPending = false
				continue
			}
			// Snapshot retained composites to preserve the prior stable-value
			// behavior and avoid keeping source thunks/environments alive.
			snapshot, snapshotErr := snapshotDistinctValue(pending, callContext)
			if snapshotErr != nil {
				return Value{}, false, fmt.Errorf("List.Distinct item %d: %w", sourceIndex-1, snapshotErr)
			}
			seen = append(seen, snapshot)
			pending = Value{}
			hasPending = false
			return snapshot, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listUnionValue performs stable union incrementally whenever the outer
// collection or one of its inner lists is generated. The first occurrence of
// each structurally equal value wins.
func listUnionValue(lists Value, context *EvaluationContext) (Value, error) {
	if lists.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Union: %w", ErrTypeMismatch)
	}
	outer, err := NewListIterator(lists, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Union: %w", err)
	}
	var outerIndex int64
	var pendingList Value
	var hasPendingList bool
	var inner *ListIterator
	var innerIndex int64
	var pending Value
	var hasPending bool
	var compared int
	seen := make([]Value, 0)
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if inner == nil {
				if !hasPendingList {
					candidate, ok, nextErr := outer.NextWithContext(callContext)
					if nextErr != nil {
						return Value{}, false, fmt.Errorf("List.Union input %d: %w", outerIndex, nextErr)
					}
					if !ok {
						return Value{}, false, nil
					}
					pendingList = candidate
					hasPendingList = true
				}
				var listErr error
				inner, listErr = NewListIterator(pendingList, callContext)
				if listErr != nil {
					return Value{}, false, fmt.Errorf("List.Union input %d: %w", outerIndex, listErr)
				}
				pendingList = Value{}
				hasPendingList = false
				innerIndex = 0
				outerIndex++
			}
			if !hasPending {
				item, ok, nextErr := inner.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.Union input %d item %d: %w", outerIndex-1, innerIndex, nextErr)
				}
				if !ok {
					inner = nil
					continue
				}
				pending = item
				hasPending = true
				compared = 0
				innerIndex++
			}
			duplicate := false
			for compared < len(seen) {
				equal, compareErr := valuesEqualWithContext(pending, seen[compared], callContext)
				if compareErr != nil {
					return Value{}, false, fmt.Errorf("List.Union input %d item %d comparison %d: %w", outerIndex-1, innerIndex-1, compared, compareErr)
				}
				compared++
				if equal {
					duplicate = true
					break
				}
			}
			if duplicate {
				pending = Value{}
				hasPending = false
				continue
			}
			snapshot, snapshotErr := snapshotDistinctValue(pending, callContext)
			if snapshotErr != nil {
				return Value{}, false, fmt.Errorf("List.Union input %d item %d: %w", outerIndex-1, innerIndex-1, snapshotErr)
			}
			seen = append(seen, snapshot)
			pending = Value{}
			hasPending = false
			return snapshot, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

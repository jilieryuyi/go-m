package runtime

import (
	"errors"
	"fmt"
)

// listRemoveNullsValue creates a streaming null filter. The iterator advances
// only after a successful read, so transient consumer failures can be retried.
func listRemoveNullsValue(list Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.RemoveNulls: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	if list.listGenerator == nil {
		iterator, err := NewListIterator(list, context)
		if err != nil {
			return Value{}, fmt.Errorf("List.RemoveNulls: %w", err)
		}
		defer iterator.Close()
		out := make([]Value, 0)
		for index := int64(0); ; index++ {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return Value{}, fmt.Errorf("List.RemoveNulls item %d: %w", index, nextErr)
			}
			if !ok {
				break
			}
			if item.Kind() == KindNull {
				continue
			}
			if err := reserveListOutputBytesScaled(context, 1, 2, "List.RemoveNulls"); err != nil {
				return Value{}, fmt.Errorf("List.RemoveNulls item %d: %w", index, err)
			}
			out = append(out, item)
		}
		return listValueOwned(out), nil
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.RemoveNulls: %w", err)
	}
	var sourceIndex int64
	generator := &listGeneratorData{budgetStage: true}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			item, ok, nextErr := iterator.NextWithContext(callContext)
			if nextErr != nil {
				wrapped := fmt.Errorf("List.RemoveNulls item %d: %w", sourceIndex, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.RemoveNulls")
			}
			if !ok {
				if closeErr := finishListStreamIterator(&iterator, nil, "List.RemoveNulls"); closeErr != nil {
					return Value{}, false, closeErr
				}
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
	if context == nil {
		context = NewEvaluationContext()
	}
	if predicate.Kind() != KindFunction {
		return Value{}, fmt.Errorf("List.Select predicate: %w", ErrTypeMismatch)
	}
	if list.listGenerator == nil {
		iterator, err := NewListIterator(list, context)
		if err != nil {
			return Value{}, fmt.Errorf("List.Select: %w", err)
		}
		defer iterator.Close()
		out := make([]Value, 0)
		for index := int64(0); ; index++ {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return Value{}, fmt.Errorf("List.Select item %d: %w", index, nextErr)
			}
			if !ok {
				break
			}
			result, callErr := invokeHostFunctionWithBudgetedArg(predicate, item, context, "List.Select predicate")
			if callErr != nil {
				return Value{}, fmt.Errorf("List.Select item %d: %w", index, callErr)
			}
			keep, valid := result.Logical()
			if !valid {
				return Value{}, fmt.Errorf("%w: List.Select predicate must return logical", ErrTypeMismatch)
			}
			if keep {
				if err := reserveListOutputBytesScaled(context, 1, 2, "List.Select"); err != nil {
					return Value{}, fmt.Errorf("List.Select item %d: %w", index, err)
				}
				out = append(out, item)
			}
		}
		return listValueOwned(out), nil
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Select: %w", err)
	}
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var predicateCompleted bool
	var predicateKeep bool
	// A nested Select consumes its source's already-budgeted output row. Only
	// introduce a new stage when the source iterator does not own one.
	generator := &listGeneratorData{budgetStage: list.listGenerator == nil || !list.listGenerator.budgetStage}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("List.Select item %d: %w", sourceIndex, nextErr)
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Select")
				}
				if !ok {
					if closeErr := finishListStreamIterator(&iterator, nil, "List.Select"); closeErr != nil {
						return Value{}, false, closeErr
					}
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				sourceIndex++
			}
			if !predicateCompleted {
				restore := callContext.deferPostCancellationForCallback()
				result, callErr := invokeHostFunctionWithBudgetedArg(predicate, pending, callContext, "List.Select predicate")
				restore()
				if callErr != nil {
					wrapped := fmt.Errorf("List.Select item %d: %w", sourceIndex-1, callErr)
					if isTransientEvaluationError(callErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Select")
				}
				keep, valid := result.Logical()
				if !valid {
					wrapped := fmt.Errorf("%w: List.Select predicate must return logical", ErrTypeMismatch)
					return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Select")
				}
				predicateKeep = keep
				predicateCompleted = true
			}
			// Store the successful predicate outcome before observing cancellation.
			// A retry under a fresh context must not repeat user callback side effects.
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			item := pending
			pending = Value{}
			hasPending = false
			keep := predicateKeep
			predicateCompleted = false
			predicateKeep = false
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
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Distinct: %w", err)
	}
	seen := &listValueSet{}
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var pendingSnapshot Value
	var hasPendingSnapshot bool
	var snapshotState *distinctSnapshotState
	var compared int
	var completedOutput Value
	var hasCompletedOutput bool
	var completedOutputIndex int64
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if hasCompletedOutput && outputIndex == completedOutputIndex {
			result := completedOutput
			completedOutput = Value{}
			hasCompletedOutput = false
			return result, true, nil
		}
		if hasCompletedOutput && outputIndex > completedOutputIndex {
			completedOutput = Value{}
			hasCompletedOutput = false
		}
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("List.Distinct item %d: %w", sourceIndex, nextErr)
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Distinct")
				}
				if !ok {
					if closeErr := finishListStreamIterator(&iterator, nil, "List.Distinct"); closeErr != nil {
						return Value{}, false, closeErr
					}
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				hasPendingSnapshot = false
				snapshotState = nil
				pendingSnapshot = Value{}
				compared = 0
				sourceIndex++
			}
			duplicate, compareErr := seen.contains(pending, callContext, &compared)
			if compareErr != nil {
				wrapped := fmt.Errorf("List.Distinct item %d comparison %d: %w", sourceIndex-1, compared, compareErr)
				if isTransientEvaluationError(compareErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Distinct")
			}
			if duplicate {
				pending = Value{}
				hasPending = false
				continue
			}
			// Snapshot retained composites to preserve the prior stable-value
			// behavior and avoid keeping source thunks/environments alive.
			if !hasPendingSnapshot {
				if snapshotState == nil {
					snapshotState = newDistinctSnapshotState(pending)
				}
				snapshot, snapshotErr := snapshotState.snapshot(callContext)
				if snapshotErr != nil {
					wrapped := fmt.Errorf("List.Distinct item %d: %w", sourceIndex-1, snapshotErr)
					if isTransientEvaluationError(snapshotErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Distinct")
				}
				pendingSnapshot = snapshot
				hasPendingSnapshot = true
			}
			if err := seen.addWithContext(pendingSnapshot, callContext, fmt.Sprintf("List.Distinct item %d", sourceIndex-1)); err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, finishListStreamIterator(&iterator, err, "List.Distinct")
			}
			completedOutput = pendingSnapshot
			completedOutputIndex = outputIndex
			hasCompletedOutput = true
			pending = Value{}
			pendingSnapshot = Value{}
			snapshotState = nil
			hasPending = false
			hasPendingSnapshot = false
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			return completedOutput, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listUnionValue performs stable union incrementally whenever the outer
// collection or one of its inner lists is generated. The first occurrence of
// each structurally equal value wins.
func listUnionValue(lists Value, context *EvaluationContext) (Value, error) {
	if err := validateKnownListSetInputs(lists, "Union"); err != nil {
		return Value{}, err
	}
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
	var pendingSnapshot Value
	var hasPendingSnapshot bool
	var snapshotState *distinctSnapshotState
	var compared int
	seen := &listValueSet{}
	var completedOutput Value
	var hasCompletedOutput bool
	var completedOutputIndex int64
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if hasCompletedOutput && outputIndex == completedOutputIndex {
			result := completedOutput
			completedOutput = Value{}
			hasCompletedOutput = false
			return result, true, nil
		}
		if hasCompletedOutput && outputIndex > completedOutputIndex {
			completedOutput = Value{}
			hasCompletedOutput = false
		}
		for {
			if inner == nil {
				if !hasPendingList {
					candidate, ok, nextErr := outer.NextWithContext(callContext)
					if nextErr != nil {
						wrapped := fmt.Errorf("List.Union input %d: %w", outerIndex, nextErr)
						if isTransientEvaluationError(nextErr) {
							return Value{}, false, wrapped
						}
						return Value{}, false, finishListStreamIterators(&outer, &inner, wrapped, "List.Union")
					}
					if !ok {
						if closeErr := finishListStreamIterators(&outer, &inner, nil, "List.Union"); closeErr != nil {
							return Value{}, false, closeErr
						}
						return Value{}, false, nil
					}
					pendingList = candidate
					hasPendingList = true
				}
				var listErr error
				inner, listErr = NewListIterator(pendingList, callContext)
				if listErr != nil {
					wrapped := fmt.Errorf("List.Union input %d: %w", outerIndex, listErr)
					return Value{}, false, finishListStreamIterators(&outer, &inner, wrapped, "List.Union")
				}
				pendingList = Value{}
				hasPendingList = false
				innerIndex = 0
				outerIndex++
			}
			if !hasPending {
				item, ok, nextErr := inner.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("List.Union input %d item %d: %w", outerIndex-1, innerIndex, nextErr)
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterators(&outer, &inner, wrapped, "List.Union")
				}
				if !ok {
					if closeErr := finishListStreamIterator(&inner, nil, "List.Union inner"); closeErr != nil {
						return Value{}, false, finishListStreamIterators(&outer, nil, closeErr, "List.Union")
					}
					continue
				}
				pending = item
				hasPending = true
				hasPendingSnapshot = false
				snapshotState = nil
				pendingSnapshot = Value{}
				compared = 0
				innerIndex++
			}
			duplicate, compareErr := seen.contains(pending, callContext, &compared)
			if compareErr != nil {
				wrapped := fmt.Errorf("List.Union input %d item %d comparison %d: %w", outerIndex-1, innerIndex-1, compared, compareErr)
				if isTransientEvaluationError(compareErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListStreamIterators(&outer, &inner, wrapped, "List.Union")
			}
			if duplicate {
				pending = Value{}
				hasPending = false
				continue
			}
			if !hasPendingSnapshot {
				if snapshotState == nil {
					snapshotState = newDistinctSnapshotState(pending)
				}
				snapshot, snapshotErr := snapshotState.snapshot(callContext)
				if snapshotErr != nil {
					wrapped := fmt.Errorf("List.Union input %d item %d: %w", outerIndex-1, innerIndex-1, snapshotErr)
					if isTransientEvaluationError(snapshotErr) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListStreamIterators(&outer, &inner, wrapped, "List.Union")
				}
				pendingSnapshot = snapshot
				hasPendingSnapshot = true
			}
			if err := seen.addWithContext(pendingSnapshot, callContext, fmt.Sprintf("List.Union input %d item %d", outerIndex-1, innerIndex-1)); err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				return Value{}, false, finishListStreamIterators(&outer, &inner, err, "List.Union")
			}
			completedOutput = pendingSnapshot
			completedOutputIndex = outputIndex
			hasCompletedOutput = true
			pending = Value{}
			pendingSnapshot = Value{}
			snapshotState = nil
			hasPending = false
			hasPendingSnapshot = false
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			return completedOutput, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// finishListStreamIterator closes an adapter-owned cursor on terminal paths.
// Transient evaluation errors deliberately retain the cursor for retry.
func finishListStreamIterator(iterator **ListIterator, terminalErr error, operation string) error {
	if iterator == nil || *iterator == nil {
		return terminalErr
	}
	closeErr := (*iterator).Close()
	*iterator = nil
	if closeErr == nil {
		return terminalErr
	}
	closeErr = fmt.Errorf("%s iterator close: %w", operation, closeErr)
	if terminalErr != nil {
		return errors.Join(terminalErr, closeErr)
	}
	return closeErr
}

func finishListStreamIterators(first, second **ListIterator, terminalErr error, operation string) error {
	result := terminalErr
	for _, slot := range []**ListIterator{first, second} {
		if slot == nil || *slot == nil {
			continue
		}
		if err := (*slot).Close(); err != nil {
			result = errors.Join(result, fmt.Errorf("%s iterator close: %w", operation, err))
		}
		*slot = nil
	}
	return result
}

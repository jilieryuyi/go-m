package runtime

import (
	"errors"
	"fmt"
)

// listSetFilterValue streams the first input for Intersect and Difference.
// Remaining inputs are indexed once because membership in every later list
// must be known before a first-input item can be emitted.
func listSetFilterValue(first Value, remaining []Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	builders := make([]listSetMembershipBuilder, len(remaining))
	for listIndex, list := range remaining {
		if list.Kind() != KindList {
			terminalErr := fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, ErrTypeMismatch)
			return Value{}, errors.Join(terminalErr, closeListSetBuilders(builders, operation))
		}
		builder, err := newListSetMembershipBuilder(list, context)
		if err != nil {
			terminalErr := fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, err)
			return Value{}, errors.Join(terminalErr, closeListSetBuilders(builders, operation))
		}
		builders[listIndex] = builder
	}
	membership := make([]listValueSet, len(builders))
	for listIndex := range builders {
		done, err := builders[listIndex].advance(context, operation, listIndex+1)
		if err != nil {
			return Value{}, errors.Join(err, closeListSetBuilders(builders, operation))
		}
		if !done {
			terminalErr := fmt.Errorf("List.%s input %d: membership index did not complete", operation, listIndex+1)
			return Value{}, errors.Join(terminalErr, closeListSetBuilders(builders, operation))
		}
		membership[listIndex] = builders[listIndex].set
	}
	return listSetFilterValueWithMembership(first, membership, context, operation)
}

// listSetFilterValueWithMembership creates the streaming first-input filter
// after all later-input membership indexes have been prepared.
func listSetFilterValueWithMembership(first Value, membership []listValueSet, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(first, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.%s first input: %w", operation, err)
	}
	seen := &listValueSet{}
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var pendingSnapshot Value
	var hasPendingSnapshot bool
	var snapshotState *distinctSnapshotState
	var seenIndex int
	var seenAddCursor int
	var listIndex int
	var itemIndex int
	var foundInList bool
	var completedOutput Value
	var hasCompletedOutput bool
	var completedOutputIndex int64
	var terminalErr error

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if hasCompletedOutput && outputIndex == completedOutputIndex {
			// The prior attempt finished a successful callback but was not
			// published under a cancelled/insufficient context. Publish that
			// same indexed output on retry without repeating state mutation.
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
					wrapped := fmt.Errorf("List.%s first input item %d: %w", operation, sourceIndex, nextErr)
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, wrapped
					}
					terminalErr = finishListStreamIterator(&iterator, wrapped, "List."+operation)
					return Value{}, false, terminalErr
				}
				if !ok {
					if closeErr := finishListStreamIterator(&iterator, nil, "List."+operation); closeErr != nil {
						terminalErr = closeErr
						return Value{}, false, terminalErr
					}
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				hasPendingSnapshot = false
				snapshotState = nil
				pendingSnapshot = Value{}
				seenIndex = 0
				seenAddCursor = 0
				listIndex = 0
				itemIndex = 0
				foundInList = false
				sourceIndex++
			}

			duplicate, compareErr := seen.contains(pending, callContext, &seenIndex)
			if compareErr != nil {
				wrapped := fmt.Errorf("List.%s first input item %d duplicate comparison %d: %w", operation, sourceIndex-1, seenIndex, compareErr)
				if isTransientEvaluationError(compareErr) {
					return Value{}, false, wrapped
				}
				terminalErr = finishListStreamIterator(&iterator, wrapped, "List."+operation)
				return Value{}, false, terminalErr
			}
			if duplicate {
				pending = Value{}
				hasPending = false
				continue
			}

			keep := true
			for listIndex < len(membership) {
				if !foundInList {
					var compareErr error
					foundInList, compareErr = membership[listIndex].contains(pending, callContext, &itemIndex)
					if compareErr != nil {
						wrapped := fmt.Errorf("List.%s input %d item comparison %d: %w", operation, listIndex+1, itemIndex, compareErr)
						if isTransientEvaluationError(compareErr) {
							return Value{}, false, wrapped
						}
						terminalErr = finishListStreamIterator(&iterator, wrapped, "List."+operation)
						return Value{}, false, terminalErr
					}
				}
				if operation == "intersect" && !foundInList {
					keep = false
					break
				}
				if operation == "difference" && foundInList {
					keep = false
					break
				}
				listIndex++
				itemIndex = 0
				foundInList = false
			}

			if !keep {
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
					wrapped := fmt.Errorf("List.%s first input item %d: %w", operation, sourceIndex-1, snapshotErr)
					if isTransientEvaluationError(snapshotErr) {
						return Value{}, false, wrapped
					}
					snapshotState.abort()
					terminalErr = finishListStreamIterator(&iterator, wrapped, "List."+operation)
					return Value{}, false, terminalErr
				}
				pendingSnapshot = snapshot
				hasPendingSnapshot = true
			}
			if err := addListSetDistinctIndex(seen, pendingSnapshot, callContext, operation, sourceIndex-1, &seenAddCursor); err != nil {
				if isTransientEvaluationError(err) {
					return Value{}, false, err
				}
				terminalErr = finishListStreamIterator(&iterator, err, "List."+operation)
				return Value{}, false, terminalErr
			}
			// The membership set is already mutated. Keep the output in a
			// durable indexed slot until the generator successfully publishes it;
			// cancellation in this narrow window must not turn it into a duplicate.
			completedOutput = pendingSnapshot
			completedOutputIndex = outputIndex
			hasCompletedOutput = true
			pending = Value{}
			pendingSnapshot = Value{}
			snapshotState = nil
			hasPending = false
			hasPendingSnapshot = false
			seenAddCursor = 0
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			return completedOutput, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

func addListSetDistinctIndex(set *listValueSet, value Value, context *EvaluationContext, operation string, itemIndex int64, cursor *int) error {
	if err := set.addWithContextCursor(value, context,
		fmt.Sprintf("List.%s first input item %d", operation, itemIndex), cursor); err != nil {
		return fmt.Errorf("List.%s first input item %d distinct index: %w", operation, itemIndex, err)
	}
	return nil
}

func closeListSetBuilders(builders []listSetMembershipBuilder, operation string) error {
	var result error
	for index := range builders {
		if err := builders[index].close(operation, index+1); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

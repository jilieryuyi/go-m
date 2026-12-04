package runtime

import "fmt"

// listSetFilterValue streams the first input for Intersect and Difference.
// Remaining inputs are materialized once because membership in every later
// list must be known before a first-input item can be emitted. Output order is
// stable and duplicate first-input values are suppressed.
func listSetFilterValue(first Value, remaining []Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil { context = NewEvaluationContext() }
	membership := make([]listValueSet, len(remaining))
	for listIndex, list := range remaining {
		if list.Kind() != KindList {
			return Value{}, fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, ErrTypeMismatch)
		}
		items, err := list.ListWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, err)
		}
		for itemIndex, item := range items {
			if err := membership[listIndex].addWithContext(item, context, fmt.Sprintf("List.%s input %d item %d", operation, listIndex+1, itemIndex)); err != nil {
				return Value{}, err
			}
		}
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
	var listIndex int
	var itemIndex int
	var foundInList bool

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.%s first input item %d: %w", operation, sourceIndex, nextErr)
				}
				if !ok {
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				hasPendingSnapshot = false
				snapshotState = nil
				pendingSnapshot = Value{}
				seenIndex = 0
				listIndex = 0
				itemIndex = 0
				foundInList = false
				sourceIndex++
			}

			duplicate, compareErr := seen.contains(pending, callContext, &seenIndex)
			if compareErr != nil {
				return Value{}, false, fmt.Errorf("List.%s first input item %d duplicate comparison %d: %w", operation, sourceIndex-1, seenIndex, compareErr)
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
						return Value{}, false, fmt.Errorf("List.%s input %d item comparison %d: %w", operation, listIndex+1, itemIndex, compareErr)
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
					return Value{}, false, fmt.Errorf("List.%s first input item %d: %w", operation, sourceIndex-1, snapshotErr)
				}
				pendingSnapshot = snapshot
				hasPendingSnapshot = true
			}
			if err := seen.addWithContext(pendingSnapshot, callContext, fmt.Sprintf("List.%s first input item %d", operation, sourceIndex-1)); err != nil {
				return Value{}, false, err
			}
			result := pendingSnapshot
			pending = Value{}
			pendingSnapshot = Value{}
			snapshotState = nil
			hasPending = false
			hasPendingSnapshot = false
			return result, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

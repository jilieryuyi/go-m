package runtime

import "fmt"

// listSetFilterValue streams the first input for Intersect and Difference.
// Remaining inputs are materialized once because membership in every later
// list must be known before a first-input item can be emitted. Output order is
// stable and duplicate first-input values are suppressed.
func listSetFilterValue(first Value, remaining []Value, context *EvaluationContext, operation string) (Value, error) {
	membership := make([][]Value, len(remaining))
	for listIndex, list := range remaining {
		if list.Kind() != KindList {
			return Value{}, fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, ErrTypeMismatch)
		}
		items, err := list.ListWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("List.%s input %d: %w", operation, listIndex+1, err)
		}
		membership[listIndex] = items
	}

	iterator, err := NewListIterator(first, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.%s first input: %w", operation, err)
	}
	seen := make([]Value, 0)
	var sourceIndex int64
	var pending Value
	var hasPending bool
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
				seenIndex = 0
				listIndex = 0
				itemIndex = 0
				foundInList = false
				sourceIndex++
			}

			duplicate := false
			for seenIndex < len(seen) {
				equal, compareErr := valuesEqualWithContext(pending, seen[seenIndex], callContext)
				if compareErr != nil {
					return Value{}, false, fmt.Errorf("List.%s first input item %d duplicate comparison %d: %w", operation, sourceIndex-1, seenIndex, compareErr)
				}
				seenIndex++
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

			keep := true
			for listIndex < len(membership) {
				if !foundInList {
					for itemIndex < len(membership[listIndex]) {
						equal, compareErr := valuesEqualWithContext(pending, membership[listIndex][itemIndex], callContext)
						if compareErr != nil {
							return Value{}, false, fmt.Errorf("List.%s input %d item %d: %w", operation, listIndex+1, itemIndex, compareErr)
						}
						itemIndex++
						if equal {
							foundInList = true
							break
						}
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
			snapshot, snapshotErr := snapshotDistinctValue(pending, callContext)
			if snapshotErr != nil {
				return Value{}, false, fmt.Errorf("List.%s first input item %d: %w", operation, sourceIndex-1, snapshotErr)
			}
			seen = append(seen, snapshot)
			pending = Value{}
			hasPending = false
			return snapshot, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

package runtime

import "fmt"

// listSetFilterListsValue delays reading the outer argument list until the
// consumer requests its first result. Later inputs are then indexed by
// resumable builders; the first input remains streamed.
func listSetFilterListsValue(lists Value, context *EvaluationContext, operation string) (Value, error) {
	if lists.Kind() != KindList {
		return Value{}, fmt.Errorf("List.%s: %w", operation, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	outer, err := NewListIterator(lists, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.%s: %w", operation, err)
	}

	var outerCollected bool
	var first Value
	var remaining []Value
	var outerIndex int64
	var builders []listSetMembershipBuilder
	var membership []listValueSet
	var membershipIndex int
	var prepared bool
	var delegate *ListIterator

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if !outerCollected {
			for {
				candidate, ok, nextErr := outer.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.%s input %d: %w", operation, outerIndex, nextErr)
				}
				if !ok {
					break
				}
				if candidate.Kind() != KindList {
					return Value{}, false, fmt.Errorf("List.%s input %d: %w", operation, outerIndex, ErrTypeMismatch)
				}
				if outerIndex == 0 {
					first = candidate
				} else {
					remaining = append(remaining, candidate)
				}
				outerIndex++
			}
			outerCollected = true
			builders = make([]listSetMembershipBuilder, len(remaining))
			membership = make([]listValueSet, len(remaining))
			for index, list := range remaining {
				builder, builderErr := newListSetMembershipBuilder(list, callContext)
				if builderErr != nil {
					return Value{}, false, fmt.Errorf("List.%s input %d: %w", operation, index+1, builderErr)
				}
				builders[index] = builder
			}
		}

		for membershipIndex < len(builders) {
			done, buildErr := builders[membershipIndex].advance(callContext, operation, membershipIndex+1)
			if buildErr != nil {
				return Value{}, false, buildErr
			}
			if !done {
				return Value{}, false, nil
			}
			membership[membershipIndex] = builders[membershipIndex].set
			membershipIndex++
		}

		if !prepared {
			prepared = true
			if outerIndex == 0 {
				return Value{}, false, nil
			}
			result, resultErr := listSetFilterValueWithMembership(first, membership, callContext, operation)
			if resultErr != nil {
				prepared = false
				return Value{}, false, resultErr
			}
			delegate, err = NewListIterator(result, callContext)
			if err != nil {
				prepared = false
				return Value{}, false, err
			}
		}
		return delegate.NextWithContext(callContext)
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

package runtime

import (
	"errors"
	"fmt"
	"unsafe"
)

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
	var terminalErr error

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if terminalErr != nil { return Value{}, false, terminalErr }
		if callContext == nil { callContext = NewEvaluationContext() }
		if !outerCollected {
			for {
				candidate, ok, nextErr := outer.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("List.%s input %d: %w", operation, outerIndex, nextErr)
					if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
					terminalErr = finishListStreamIterator(&outer, wrapped, "List."+operation)
					return Value{}, false, terminalErr
				}
				if !ok {
					if closeErr := finishListStreamIterator(&outer, nil, "List."+operation); closeErr != nil { terminalErr = closeErr; return Value{}, false, terminalErr }
					break
				}
				if candidate.Kind() != KindList {
					wrapped := fmt.Errorf("List.%s input %d: %w", operation, outerIndex, ErrTypeMismatch)
					terminalErr = finishListStreamIterator(&outer, wrapped, "List."+operation)
					return Value{}, false, terminalErr
				}
				if outerIndex == 0 {
					first = candidate
				} else {
					remaining = append(remaining, candidate)
				}
				outerIndex++
			}
			outerCollected = true
			// The parallel builder and membership slices are persistent state
			// for this lazy operation. Reserve their backing storage before
			// allocating either slice so large argument lists cannot bypass the
			// evaluation byte budget.
			builderSize := int64(unsafe.Sizeof(listSetMembershipBuilder{}))
			membershipSize := int64(unsafe.Sizeof(listValueSet{}))
			maxInt64 := int64(^uint64(0) >> 1)
			count := int64(len(remaining))
			if (builderSize > 0 && count > maxInt64/builderSize) ||
				(membershipSize > 0 && count > maxInt64/membershipSize) {
				return Value{}, false, ErrEvaluationByteLimit
			}
			builderBytes := count * builderSize
			membershipBytes := count * membershipSize
			if builderBytes > maxInt64-membershipBytes {
				return Value{}, false, ErrEvaluationByteLimit
			}
			if err := callContext.consumeBytes(builderBytes + membershipBytes); err != nil {
				return Value{}, false, err
			}
			builders = make([]listSetMembershipBuilder, len(remaining))
			membership = make([]listValueSet, len(remaining))
			for index, list := range remaining {
				builder, builderErr := newListSetMembershipBuilder(list, callContext)
				if builderErr != nil {
					wrapped := fmt.Errorf("List.%s input %d: %w", operation, index+1, builderErr)
					terminalErr = errors.Join(finishListStreamIterator(&outer, wrapped, "List."+operation), closeListSetBuilders(builders, operation))
					return Value{}, false, terminalErr
				}
				builders[index] = builder
			}
		}

		for membershipIndex < len(builders) {
			done, buildErr := builders[membershipIndex].advance(callContext, operation, membershipIndex+1)
			if buildErr != nil {
				if isTransientEvaluationError(buildErr) { return Value{}, false, buildErr }
				terminalErr = closeListSetBuildersWithError(builders, operation, buildErr)
				return Value{}, false, terminalErr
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
				terminalErr = errors.Join(resultErr, closeListSetBuilders(builders, operation))
				return Value{}, false, terminalErr
			}
			delegate, err = NewListIterator(result, callContext)
			if err != nil {
				prepared = false
				terminalErr = err
				return Value{}, false, terminalErr
			}
		}
		item, ok, nextErr := delegate.NextWithContext(callContext)
		if nextErr != nil {
			if isTransientEvaluationError(nextErr) { return Value{}, false, nextErr }
			terminalErr = finishListStreamIterator(&delegate, nextErr, "List."+operation+" delegate")
			return Value{}, false, terminalErr
		}
		if !ok {
			if closeErr := finishListStreamIterator(&delegate, nil, "List."+operation+" delegate"); closeErr != nil { terminalErr = closeErr; return Value{}, false, terminalErr }
		}
		return item, ok, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

func closeListSetBuildersWithError(builders []listSetMembershipBuilder, operation string, terminalErr error) error {
	return errors.Join(terminalErr, closeListSetBuilders(builders, operation))
}

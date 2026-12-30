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
	if err := validateKnownListSetInputs(lists, context, operation); err != nil {
		return Value{}, err
	}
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
	var buildersInitialized bool
	var first Value
	var remaining []Value
	var pendingOuter Value
	var hasPendingOuter bool
	var outerIndex int64
	var builders []listSetMembershipBuilder
	var membership []listValueSet
	var membershipIndex int
	var prepared bool
	var delegate *ListIterator
	var completedDelegateItem Value
	var hasCompletedDelegateItem bool
	var completedDelegateOutputIndex int64
	var terminalErr error
	var completed bool

	releaseState := func() error {
		var closeErr error
		if outer != nil {
			closeErr = errors.Join(closeErr, finishListStreamIterator(&outer, nil, "List."+operation))
		}
		if delegate != nil {
			closeErr = errors.Join(closeErr, finishListStreamIterator(&delegate, nil, "List."+operation+" delegate"))
		}
		for index := range builders {
			closeErr = errors.Join(closeErr, builders[index].close(operation, index+1))
			builders[index].pending = Value{}
			builders[index].set = listValueSet{}
		}
		builders = nil
		membership = nil
		remaining = nil
		first = Value{}
		pendingOuter = Value{}
		hasPendingOuter = false
		completedDelegateItem = Value{}
		hasCompletedDelegateItem = false
		return closeErr
	}

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if completed {
			return Value{}, false, nil
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		// The delegate cursor may have advanced successfully before the outer
		// generator observes cancellation at its publication boundary. Retain
		// that completed item by output index so a retry cannot skip it.
		if hasCompletedDelegateItem {
			if outputIndex == completedDelegateOutputIndex {
				item := completedDelegateItem
				completedDelegateItem = Value{}
				hasCompletedDelegateItem = false
				return item, true, nil
			}
			if outputIndex > completedDelegateOutputIndex {
				completedDelegateItem = Value{}
				hasCompletedDelegateItem = false
			}
		}
		if !outerCollected {
			for {
				if !hasPendingOuter {
					candidate, ok, nextErr := outer.NextWithContext(callContext)
					if nextErr != nil {
						wrapped := fmt.Errorf("List.%s input %d: %w", operation, outerIndex, nextErr)
						if isTransientEvaluationError(nextErr) {
							return Value{}, false, wrapped
						}
						terminalErr = errors.Join(finishListStreamIterator(&outer, wrapped, "List."+operation), releaseState())
						return Value{}, false, terminalErr
					}
					if !ok {
						if closeErr := finishListStreamIterator(&outer, nil, "List."+operation); closeErr != nil {
							terminalErr = errors.Join(closeErr, releaseState())
							return Value{}, false, terminalErr
						}
						break
					}
					pendingOuter = candidate
					hasPendingOuter = true
				}
				if pendingOuter.Kind() != KindList {
					wrapped := fmt.Errorf("List.%s input %d: %w", operation, outerIndex, ErrTypeMismatch)
					terminalErr = errors.Join(finishListStreamIterator(&outer, wrapped, "List."+operation), releaseState())
					return Value{}, false, terminalErr
				}
				if outerIndex == 0 {
					first = pendingOuter
				} else if err := appendListSetOuterInput(&remaining, pendingOuter, callContext); err != nil {
					return Value{}, false, err
				}
				pendingOuter = Value{}
				hasPendingOuter = false
				outerIndex++
			}
			outerCollected = true
		}

		if !buildersInitialized {
			// The parallel builder and membership slices are persistent state
			// for this lazy operation. Reserve their backing storage before
			// allocating either slice so large argument lists cannot bypass the
			// evaluation byte budget. Keep this phase retryable: outer input
			// collection may already be complete when the reservation fails.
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
			builders, err = newListSetMembershipBuilders(remaining, callContext, operation)
			if err != nil {
				terminalErr = errors.Join(err, releaseState())
				return Value{}, false, terminalErr
			}
			membership = make([]listValueSet, len(remaining))
			// Builders now own the per-input iterators; drop the temporary
			// outer-input slice so its backing array can be reclaimed.
			remaining = nil
			buildersInitialized = true
		}

		for membershipIndex < len(builders) {
			done, buildErr := builders[membershipIndex].advance(callContext, operation, membershipIndex+1)
			if buildErr != nil {
				if isTransientEvaluationError(buildErr) {
					return Value{}, false, buildErr
				}
				terminalErr = errors.Join(buildErr, releaseState())
				return Value{}, false, terminalErr
			}
			if !done {
				return Value{}, false, nil
			}
			membership[membershipIndex] = takeListSetMembershipIndex(&builders[membershipIndex])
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
				if isTransientEvaluationError(resultErr) {
					return Value{}, false, resultErr
				}
				terminalErr = errors.Join(resultErr, releaseState())
				return Value{}, false, terminalErr
			}
			delegate, err = NewListIterator(result, callContext)
			if err != nil {
				prepared = false
				terminalErr = errors.Join(err, releaseState())
				return Value{}, false, terminalErr
			}
		}
		item, ok, nextErr := delegate.NextWithContextCommitCallbackResultWithoutCacheCharge(callContext)
		if nextErr != nil {
			if isTransientEvaluationError(nextErr) {
				return Value{}, false, nextErr
			}
			terminalErr = errors.Join(finishListStreamIterator(&delegate, nextErr, "List."+operation+" delegate"), releaseState())
			return Value{}, false, terminalErr
		}
		if !ok {
			if closeErr := releaseState(); closeErr != nil {
				terminalErr = closeErr
				return Value{}, false, terminalErr
			}
			completed = true
			return Value{}, false, nil
		}
		completedDelegateItem = item
		completedDelegateOutputIndex = outputIndex
		hasCompletedDelegateItem = true
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

func closeListSetBuildersWithError(builders []listSetMembershipBuilder, operation string, terminalErr error) error {
	return errors.Join(terminalErr, closeListSetBuilders(builders, operation))
}

func newListSetMembershipBuilders(lists []Value, context *EvaluationContext, operation string) ([]listSetMembershipBuilder, error) {
	builders := make([]listSetMembershipBuilder, len(lists))
	for index, list := range lists {
		builder, err := newListSetMembershipBuilder(list, context)
		if err != nil {
			wrapped := fmt.Errorf("List.%s input %d: %w", operation, index+1, err)
			return nil, errors.Join(wrapped, closeListSetBuilders(builders[:index], operation))
		}
		builders[index] = builder
	}
	return builders, nil
}

// appendListSetOuterInput grows the retained outer-input slice explicitly so
// its exact backing-array growth can be reserved before allocation. The caller
// keeps the item pending when this function returns a transient budget error.
func appendListSetOuterInput(values *[]Value, value Value, context *EvaluationContext) error {
	if values == nil {
		return ErrEvaluationByteLimit
	}
	current := *values
	if len(current) == cap(current) {
		maxInt := int(^uint(0) >> 1)
		newCapacity := cap(current) * 2
		if newCapacity < 1 {
			newCapacity = 1
		}
		if newCapacity < cap(current) || newCapacity > maxInt/int(unsafe.Sizeof(Value{})) {
			return ErrEvaluationByteLimit
		}
		delta := newCapacity - cap(current)
		bytes := int64(delta) * int64(unsafe.Sizeof(Value{}))
		if err := context.consumeBytes(bytes); err != nil {
			return err
		}
		grown := make([]Value, len(current), newCapacity)
		copy(grown, current)
		current = grown
		*values = current
	}
	*values = append(current, value)
	return nil
}

// takeListSetMembershipIndex transfers a completed membership index out of
// its builder. The builder no longer needs the map after EOF; clearing the
// field prevents the builder slice from retaining an extra map reference.
func takeListSetMembershipIndex(builder *listSetMembershipBuilder) listValueSet {
	if builder == nil {
		return listValueSet{}
	}
	set := builder.set
	builder.set = listValueSet{}
	return set
}

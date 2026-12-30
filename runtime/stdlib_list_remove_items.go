package runtime

import (
	"errors"
	"fmt"
)

func listRemoveItemsValue(listValue Value, valuesValue Value, context *EvaluationContext) (Value, error) {
	if listValue.Kind() != KindList {
		return Value{}, fmt.Errorf("List.RemoveItems input 1: %w", ErrTypeMismatch)
	}
	if valuesValue.Kind() != KindList {
		return Value{}, fmt.Errorf("List.RemoveItems input 2: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	builder, err := newListSetMembershipBuilder(valuesValue, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.RemoveItems input 2: %w", err)
	}
	indexReady := false
	var membership listValueSet

	generator := &listGeneratorData{}
	var iterator *ListIterator
	var pending Value
	var hasPending bool
	var sourceIndex int64
	var itemIndex int
	var completedOutput Value
	var hasCompletedOutput bool
	var completedOutputIndex int64
	var terminalErr error
	var releaseIterator func(error) error = func(err error) error {
		return finishListStreamIterator(&iterator, err, "List.RemoveItems")
	}

	generator.next = func(callContext *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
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
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if !indexReady {
			done, buildErr := builder.advance(callContext, "RemoveItems", 2)
			if buildErr != nil {
				if isTransientEvaluationError(buildErr) {
					return Value{}, false, buildErr
				}
				terminalErr = errors.Join(buildErr, releaseIterator(nil), builder.close("RemoveItems", 2))
				return Value{}, false, terminalErr
			}
			if !done {
				return Value{}, false, nil
			}
			membership = takeListSetMembershipIndex(&builder)
			indexReady = true
			if err := builder.close("RemoveItems", 2); err != nil {
				terminalErr = errors.Join(err, releaseIterator(nil))
				return Value{}, false, terminalErr
			}
		}
		if iterator == nil {
			created, err := NewListIterator(listValue, callContext)
			if err != nil {
				wrapped := fmt.Errorf("List.RemoveItems input 1: %w", err)
				if isTransientEvaluationError(err) {
					return Value{}, false, wrapped
				}
				terminalErr = errors.Join(wrapped, builder.close("RemoveItems", 2))
				return Value{}, false, terminalErr
			}
			iterator = created
		}
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("List.RemoveItems item %d: %w", sourceIndex, nextErr)
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, wrapped
					}
					terminalErr = releaseIterator(wrapped)
					return Value{}, false, terminalErr
				}
				if !ok {
					if closeErr := releaseIterator(nil); closeErr != nil {
						terminalErr = closeErr
						return Value{}, false, terminalErr
					}
					return Value{}, false, nil
				}
				pending = item
				hasPending = true
				itemIndex = 0
				sourceIndex++
			}
			removed, compareErr := membership.contains(pending, callContext, &itemIndex)
			if compareErr != nil {
				wrapped := fmt.Errorf("List.RemoveItems item %d comparison %d: %w", sourceIndex-1, itemIndex, compareErr)
				if isTransientEvaluationError(compareErr) {
					return Value{}, false, wrapped
				}
				terminalErr = releaseIterator(wrapped)
				return Value{}, false, terminalErr
			}
			if removed {
				pending = Value{}
				hasPending = false
				continue
			}
			completedOutput = pending
			completedOutputIndex = outputIndex
			hasCompletedOutput = true
			pending = Value{}
			hasPending = false
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			return completedOutput, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

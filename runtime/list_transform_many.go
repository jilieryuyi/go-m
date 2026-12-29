package runtime

import (
	"errors"
	"fmt"
)

// listTransformManyValue lazily flattens the lists returned by a collection
// transform. It keeps at most one outer item and one inner item pending.
func listTransformManyValue(source, collectionTransform, resultTransform Value, context *EvaluationContext) Value {
	outer, outerErr := NewListIterator(source, context)
	generator := &listGeneratorData{}
	if outerErr != nil {
		generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
			return Value{}, false, fmt.Errorf("List.TransformMany source: %w", outerErr)
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	var outerIndex int64
	var activeOuterIndex int64
	var outerValue Value
	var haveOuter bool
	var inner *ListIterator
	var innerValue Value
	var haveInner bool
	var pendingCollection Value
	var hasPendingCollection bool

	// As with List.Transform, retain a completed output until the generator
	// advances to the next output index. This closes the cancellation window
	// between a successful host callback and generator publication.
	var completed bool
	var completedIndex int64
	var completedValue Value

	generator.next = func(ctx *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if completed {
			if outputIndex == completedIndex {
				return completedValue, true, nil
			}
			if outputIndex > completedIndex {
				completed = false
				completedValue = Value{}
				innerValue = Value{}
				haveInner = false
			}
		}

		for {
			if hasPendingCollection {
				iterator, err := NewListIterator(pendingCollection, ctx)
				if err != nil {
					wrapped := fmt.Errorf("List.TransformMany collection item %d: %w", activeOuterIndex, err)
					return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
				}
				inner = iterator
				pendingCollection = Value{}
				hasPendingCollection = false
				haveOuter = false
				outerIndex++
			}

			if haveInner {
				restoreCancellation := ctx.deferPostCancellationForCallback()
				result, err := invokeHostFunctionWithBudgetedArgs2(resultTransform, outerValue, innerValue, ctx, "List.TransformMany result callback")
				restoreCancellation()
				if err != nil {
					wrapped := fmt.Errorf("List.TransformMany result item %d: %w", activeOuterIndex, err)
					if isTransientEvaluationError(err) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
				}
				completed = true
				completedIndex = outputIndex
				completedValue = result
				return completedValue, true, nil
			}

			if inner != nil {
				item, ok, err := inner.NextWithContextWithoutRowCharge(ctx)
				if err != nil {
					wrapped := fmt.Errorf("List.TransformMany collection item %d: %w", activeOuterIndex, err)
					if isTransientEvaluationError(err) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
				}
				if ok {
					innerValue = item
					haveInner = true
					continue
				}
				if closeErr := inner.Close(); closeErr != nil {
					inner = nil
					return Value{}, false, finishListTransformMany(&outer, &inner,
						fmt.Errorf("List.TransformMany inner iterator close: %w", closeErr))
				}
				inner = nil
				outerValue = Value{}
			}

			if !haveOuter {
				item, ok, err := outer.NextWithContextWithoutRowCharge(ctx)
				if err != nil {
					wrapped := fmt.Errorf("List.TransformMany source item %d: %w", outerIndex, err)
					if isTransientEvaluationError(err) {
						return Value{}, false, wrapped
					}
					return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
				}
				if !ok {
					if closeErr := finishListTransformMany(&outer, &inner, nil); closeErr != nil {
						return Value{}, false, closeErr
					}
					return Value{}, false, nil
				}
				outerValue = item
				activeOuterIndex = outerIndex
				haveOuter = true
			}

			restoreCancellation := ctx.deferPostCancellationForCallback()
			collection, err := invokeHostFunctionWithBudgetedArg(collectionTransform, outerValue, ctx, "List.TransformMany collection callback")
			restoreCancellation()
			if err != nil {
				wrapped := fmt.Errorf("List.TransformMany collection transform item %d: %w", outerIndex, err)
				if isTransientEvaluationError(err) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
			}
			if collection.Kind() != KindList {
				wrapped := fmt.Errorf("%w: List.TransformMany collection transform item %d must return a list", ErrTypeMismatch, outerIndex)
				return Value{}, false, finishListTransformMany(&outer, &inner, wrapped)
			}
			pendingCollection = collection
			hasPendingCollection = true
			// A callback is allowed to ignore cancellation and still return a
			// value. Retain that value so retry does not repeat side effects.
			if err := ctx.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
		}
	}
	return Value{kind: KindList, listGenerator: generator}
}

func finishListTransformMany(outer, inner **ListIterator, terminalErr error) error {
	var closeErr error
	if inner != nil && *inner != nil {
		if err := (*inner).Close(); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("inner iterator close: %w", err))
		}
		*inner = nil
	}
	if outer != nil && *outer != nil {
		if err := (*outer).Close(); err != nil {
			closeErr = errors.Join(closeErr, fmt.Errorf("outer iterator close: %w", err))
		}
		*outer = nil
	}
	if closeErr == nil {
		return terminalErr
	}
	if terminalErr != nil {
		return errors.Join(terminalErr, closeErr)
	}
	return closeErr
}

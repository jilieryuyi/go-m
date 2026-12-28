package runtime

import (
	"errors"
	"fmt"
)

// listTransformPipeline stores consecutive List.Transform callbacks over one
// source. It is immutable after publication and is shared by fused wrappers.
type listTransformPipeline struct {
	source     Value
	transforms []Value
}

// listTransformPipelineValue builds one memoized generator for a transform
// chain. A failed stage remains pending, so retry resumes at that stage rather
// than re-running successful callbacks or advancing the source iterator.
func listTransformPipelineValue(source Value, transforms []Value) Value {
	copied := append([]Value(nil), transforms...)
	iterator, err := NewListIterator(source, nil)
	generator := &listGeneratorData{
		pipeline: &listTransformPipeline{
			source:     source,
			transforms: copied,
		},
	}
	if err != nil {
		generator.next = func(*EvaluationContext, int64) (Value, bool, error) {
			return Value{}, false, fmt.Errorf("List.Transform: %w", err)
		}
		return Value{kind: KindList, listGenerator: generator}
	}

	var sourceIndex int64
	var current Value
	var pending bool
	var stage int
	// Keep a completed output until the generator asks for the next output
	// index. The generator may reject a callback result if its context was
	// canceled immediately after the callback returned; retrying the same
	// index must return the already-computed value rather than skip the item.
	var completed bool
	var completedIndex int64
	var completedValue Value

	generator.next = func(context *EvaluationContext, outputIndex int64) (Value, bool, error) {
		if completed {
			if outputIndex == completedIndex {
				return completedValue, true, nil
			}
			if outputIndex > completedIndex {
				completed = false
				completedValue = Value{}
				current = Value{}
				pending = false
				stage = 0
				sourceIndex++
			}
		}

		if !pending {
			item, ok, nextErr := iterator.NextWithContextWithoutRowCharge(context)
			if nextErr != nil {
				wrapped := fmt.Errorf("List.Transform source item %d: %w", sourceIndex, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListTransformPipeline(&iterator, wrapped)
			}
			if !ok {
				if closeErr := finishListTransformPipeline(&iterator, nil); closeErr != nil {
					return Value{}, false, closeErr
				}
				return Value{}, false, nil
			}
			current = item
			pending = true
			stage = 0
		}

		for stage < len(copied) {
			restoreCancellation := context.deferPostCancellationForCallback()
			result, callErr := invokeHostFunctionWithBudgetedArg(copied[stage], current, context, "List.Transform callback")
			restoreCancellation()
			if callErr != nil {
				wrapped := fmt.Errorf("List.Transform stage %d item %d: %w", stage, sourceIndex, callErr)
				if isTransientEvaluationError(callErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListTransformPipeline(&iterator, wrapped)
			}
			current = result
			stage++
		}

		// The fused adapter publishes one logical output row for each
		// completed source item. Charge that row independently of any rows
		// consumed by user callbacks above. Keep the pipeline stage pending
		// when this admission fails so another consumer can retry with its
		// own evaluation budget.
		if err := context.consumeRows(1); err != nil {
			return Value{}, false, fmt.Errorf("List.Transform output item %d: %w", outputIndex, err)
		}

		completed = true
		completedIndex = outputIndex
		completedValue = current
		return completedValue, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}
}

func finishListTransformPipeline(iterator **ListIterator, terminalErr error) error {
	if iterator == nil || *iterator == nil {
		return terminalErr
	}
	closeErr := (*iterator).Close()
	*iterator = nil
	if closeErr != nil {
		closeErr = fmt.Errorf("List.Transform source iterator close: %w", closeErr)
		if terminalErr != nil {
			return errors.Join(terminalErr, closeErr)
		}
		return closeErr
	}
	return terminalErr
}

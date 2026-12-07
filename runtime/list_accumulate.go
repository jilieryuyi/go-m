package runtime

import "fmt"

// listAccumulateValue evaluates an accumulator over a list in source order.
// The iterator is consumer-context aware, so generated lists, lazy values and
// row budgets use the same execution path as the other streaming List APIs.
func listAccumulateValue(list, seed, accumulator Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Accumulate list: %w", ErrTypeMismatch)
	}
	if accumulator.Kind() != KindFunction {
		return Value{}, fmt.Errorf("List.Accumulate accumulator: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Accumulate: %w", err)
	}
	defer iterator.Close()

	state := seed
	for index := int64(0); ; index++ {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.Accumulate item %d: %w", index, nextErr)
		}
		if !ok {
			return state, nil
		}
		nextState, callErr := invokeHostFunctionWithBudgetedArgs2(accumulator, state, item, context, "List.Accumulate callback")
		if callErr != nil {
			return Value{}, fmt.Errorf("List.Accumulate accumulator item %d: %w", index, callErr)
		}
		state = nextState
	}
}

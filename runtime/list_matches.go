package runtime

import "fmt"

// listMatchesValue evaluates a predicate in source order and short-circuits as
// soon as the requested universal/existential condition is determined.
func listMatchesValue(list, predicate Value, context *EvaluationContext, all bool) (Value, error) {
	name := "List.MatchesAny"
	if all {
		name = "List.MatchesAll"
	}
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", name, ErrTypeMismatch)
	}
	if predicate.Kind() != KindFunction {
		return Value{}, fmt.Errorf("%s condition: %w", name, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", name, err)
	}
	defer iterator.Close()

	for index := int64(0); ; index++ {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", name, index, nextErr)
		}
		if !ok {
			return LogicalValue(all), nil
		}
		result, callErr := invokeHostFunctionWithBudgetedArg(predicate, item, context, "List.Matches predicate")
		if callErr != nil {
			return Value{}, fmt.Errorf("%s condition item %d: %w", name, index, callErr)
		}
		matched, isLogical := result.Logical()
		if !isLogical {
			return Value{}, fmt.Errorf("%s condition item %d: %w: expected logical value", name, index, ErrTypeMismatch)
		}
		if all && !matched {
			return LogicalValue(false), nil
		}
		if !all && matched {
			return LogicalValue(true), nil
		}
	}
}

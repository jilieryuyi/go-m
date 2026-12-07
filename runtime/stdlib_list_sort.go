package runtime

import (
	"fmt"
	"sort"
)

// listSortValue implements List.Sort's default comparer, unary key-selector,
// {keySelector, Order} and binary three-way-comparer forms. The source is
// materialized once because sorting is a blocking operation; selected keys are
// cached so user functions are never re-evaluated by sort.SliceStable.
func listSortValue(list, criteria Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Sort list: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	descending := false
	function := Value{}
	switch criteria.Kind() {
	case KindNull:
	case KindNumber:
		order, _ := criteria.Number()
		switch order.RatString() {
		case "0":
		case "1":
			descending = true
		default:
			return Value{}, fmt.Errorf("List.Sort comparisonCriteria must be Order.Ascending or Order.Descending")
		}
	case KindFunction:
		function = criteria
	case KindList:
		pair, err := criteria.ListWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("List.Sort comparisonCriteria: %w", err)
		}
		if len(pair) != 2 || pair[0].Kind() != KindFunction {
			return Value{}, fmt.Errorf("List.Sort comparisonCriteria list must be {keySelector, order}")
		}
		order, ok := pair[1].Number()
		if !ok || !order.IsInt() {
			return Value{}, fmt.Errorf("List.Sort order must be Order.Ascending or Order.Descending")
		}
		switch order.RatString() {
		case "0":
		case "1":
			descending = true
		default:
			return Value{}, fmt.Errorf("List.Sort unsupported order %s", order.RatString())
		}
		function = pair[0]
	default:
		return Value{}, fmt.Errorf("List.Sort comparisonCriteria must be an Order value, function, {function, order}, or null")
	}

	arity := 0
	if function.Kind() == KindFunction {
		switch callable := function.function.(type) {
		case *NativeFunction:
			arity = len(callable.Parameters)
		case *Closure:
			if callable.Function() != nil {
				arity = len(callable.Function().Parameters)
			}
		default:
			return Value{}, fmt.Errorf("List.Sort comparisonCriteria has unsupported callable type")
		}
		if arity != 1 && arity != 2 {
			return Value{}, fmt.Errorf("List.Sort comparisonCriteria must accept one or two arguments")
		}
		if criteria.Kind() == KindList && arity != 1 {
			return Value{}, fmt.Errorf("List.Sort {keySelector, order} requires a one-argument function")
		}
	}

	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Sort: %w", err)
	}
	values := make([]listRankedValue, 0)
	for index := int64(0); ; index++ {
		if err := context.HostContext().Err(); err != nil {
			return Value{}, fmt.Errorf("List.Sort item %d: %w", index, err)
		}
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("List.Sort item %d: %w", index, nextErr)
		}
		if !ok {
			break
		}
		key := item
		if arity == 1 {
			if err = reserveCallbackArgumentBytes(context, 1, "List.Sort key selector"); err != nil {
				return Value{}, fmt.Errorf("List.Sort key selector item %d arguments: %w", index, err)
			}
			key, err = invokeMFunction(function, []Value{item}, context)
			if err != nil {
				return Value{}, fmt.Errorf("List.Sort key selector item %d: %w", index, err)
			}
			// A host-backed selector can cancel the evaluation while it runs.
			// Observe that cancellation before reading another source item or
			// publishing a result for a single-item list.
			if err := context.HostContext().Err(); err != nil {
				return Value{}, fmt.Errorf("List.Sort key selector item %d: %w", index, err)
			}
		}
		values = append(values, listRankedValue{item: item, key: key, index: index})
		if int64(len(values)) > maxStandardListSize {
			return Value{}, fmt.Errorf("List.Sort exceeds the runtime list limit")
		}
	}

	var compareErr error
	sort.SliceStable(values, func(i, j int) bool {
		if compareErr != nil {
			return false
		}
		if err := context.HostContext().Err(); err != nil {
			compareErr = err
			return false
		}
		comparison := 0
		if arity == 2 {
			if reserveErr := reserveCallbackArgumentBytes(context, 2, "List.Sort comparer"); reserveErr != nil {
				compareErr = fmt.Errorf("List.Sort comparer items %d and %d arguments: %w", values[i].index, values[j].index, reserveErr)
				return false
			}
			result, callErr := invokeMFunction(function, []Value{values[i].item, values[j].item}, context)
			if callErr != nil {
				compareErr = fmt.Errorf("List.Sort comparer items %d and %d: %w", values[i].index, values[j].index, callErr)
				return false
			}
			// Match Table.Sort's cancellation boundary: a comparer may cancel
			// its host context even when the current comparison succeeds.
			if err := context.HostContext().Err(); err != nil {
				compareErr = err
				return false
			}
			comparison, compareErr = comparisonResultSign(result, "List.Sort")
			if compareErr != nil {
				compareErr = fmt.Errorf("List.Sort comparer items %d and %d: %w", values[i].index, values[j].index, compareErr)
				return false
			}
		} else {
			comparison, compareErr = compareListRankedValues(values[i], values[j], "List.Sort")
			if compareErr != nil {
				return false
			}
		}
		if descending {
			return comparison > 0
		}
		return comparison < 0
	})
	if compareErr != nil {
		return Value{}, fmt.Errorf("List.Sort: %w", compareErr)
	}
	// A canceled comparison may be the final comparator invocation (or sort
	// may not invoke one for a zero/one-item list). Never publish after cancel.
	if err := context.HostContext().Err(); err != nil {
		return Value{}, fmt.Errorf("List.Sort: %w", err)
	}
	items := make([]Value, len(values))
	for i, value := range values {
		items[i] = value.item
	}
	return ListValue(items...), nil
}

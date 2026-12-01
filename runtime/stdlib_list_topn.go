package runtime

import (
	"fmt"
	"sort"
)

type listRankedValue struct { item, key Value; index int64 }

// listTopNValue implements the numeric, predicate and null countOrCondition
// overloads. Numeric mode retains only N candidates; predicate mode must sort
// the complete candidate set before evaluating its leading condition run.
func listTopNValue(list, countOrCondition, criteria, includeNullsValue Value, context *EvaluationContext, greatest bool, functionName string) (Value, error) {
	if list.Kind() != KindList { return Value{}, fmt.Errorf("%s list: %w", functionName, ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }
	includeNulls, err := listIncludeNulls(includeNullsValue)
	if err != nil { return Value{}, fmt.Errorf("%s includeNulls: %w", functionName, err) }
	if criteria.Kind() != KindNull && criteria.Kind() != KindFunction { return Value{}, fmt.Errorf("%s comparisonCriteria must be a key-selector function or null", functionName) }
	countMode := countOrCondition.Kind() != KindFunction
	var count int64
	if countMode {
		if countOrCondition.Kind() == KindNull { count = 1 } else {
			count, err = standardListCount(countOrCondition, functionName+" countOrCondition")
			if err != nil { return Value{}, err }
		}
		if count == 0 { return ListValue(), nil }
	}
	iterator, err := NewListIterator(list, context)
	if err != nil { return Value{}, fmt.Errorf("%s: %w", functionName, err) }
	capacity := 1024
	if countMode && count < int64(capacity) { capacity = int(count) }
	selected := make([]listRankedValue, 0, capacity)
	for index := int64(0); ; index++ {
		if err := context.HostContext().Err(); err != nil { return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, err) }
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil { return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, nextErr) }
		if !ok { break }
		if !includeNulls && item.Kind() == KindNull { continue }
		key := item
		if criteria.Kind() == KindFunction && item.Kind() != KindNull {
			key, err = invokeMFunction(criteria, []Value{item}, context)
			if err != nil { return Value{}, fmt.Errorf("%s comparisonCriteria item %d: %w", functionName, index, err) }
		}
		candidate := listRankedValue{item:item, key:key, index:index}
		if !countMode {
			selected = append(selected, candidate)
			if int64(len(selected)) > maxStandardListSize { return Value{}, fmt.Errorf("%s exceeds the runtime list limit", functionName) }
			continue
		}
		position := len(selected)
		for i, existing := range selected {
			comparison, compareErr := compareListRankedValues(candidate, existing, functionName)
			if compareErr != nil { return Value{}, compareErr }
			if (greatest && comparison > 0) || (!greatest && comparison < 0) { position = i; break }
		}
		if int64(position) >= count { continue }
		if int64(len(selected)) < count { selected = append(selected, listRankedValue{}) }
		copy(selected[position+1:], selected[position:])
		selected[position] = candidate
	}
	if !countMode {
		if err := sortListRanked(selected, context, functionName, greatest); err != nil { return Value{}, err }
		kept := selected[:0]
		for _, candidate := range selected {
			if err := context.HostContext().Err(); err != nil { return Value{}, fmt.Errorf("%s condition item %d: %w", functionName, candidate.index, err) }
			result, callErr := invokeMFunction(countOrCondition, []Value{candidate.item}, context)
			if callErr != nil { return Value{}, fmt.Errorf("%s condition item %d: %w", functionName, candidate.index, callErr) }
			keep, valid := result.Logical()
			if !valid { return Value{}, fmt.Errorf("%s condition must return logical", functionName) }
			if !keep { break }
			kept = append(kept, candidate)
		}
		selected = kept
	}
	items := make([]Value, len(selected))
	for i, candidate := range selected { items[i] = candidate.item }
	return ListValue(items...), nil
}

func listIncludeNulls(value Value) (bool, error) {
	if value.Kind() == KindNull { return true, nil }
	include, ok := value.Logical()
	if !ok { return false, fmt.Errorf("%w: expected nullable logical", ErrTypeMismatch) }
	return include, nil
}

func compareListRankedValues(left, right listRankedValue, functionName string) (int, error) {
	if left.key.Kind() == KindNull {
		if right.key.Kind() == KindNull { return 0, nil }; return -1, nil
	}
	if right.key.Kind() == KindNull { return 1, nil }
	if left.key.Kind() != right.key.Kind() { return 0, fmt.Errorf("%s cannot compare %v with %v", functionName, left.key.Kind(), right.key.Kind()) }
	switch left.key.Kind() {
	case KindNumber:
		a, _ := left.key.Number(); b, _ := right.key.Number(); return a.Cmp(b), nil
	case KindText:
		a, _ := left.key.Text(); b, _ := right.key.Text()
		if a < b { return -1, nil }; if a > b { return 1, nil }; return 0, nil
	case KindLogical:
		a, _ := left.key.Logical(); b, _ := right.key.Logical()
		if a == b { return 0, nil }; if !a { return -1, nil }; return 1, nil
	default:
		return 0, fmt.Errorf("%s cannot order key kind %v (items %d and %d)", functionName, left.key.Kind(), left.index, right.index)
	}
}

func sortListRanked(values []listRankedValue, context *EvaluationContext, functionName string, greatest bool) error {
	var compareErr error
	sort.SliceStable(values, func(i, j int) bool {
		if compareErr != nil { return false }
		if err := context.HostContext().Err(); err != nil { compareErr = err; return false }
		comparison, err := compareListRankedValues(values[i], values[j], functionName)
		if err != nil { compareErr = err; return false }
		if greatest { return comparison > 0 }; return comparison < 0
	})
	if compareErr != nil { return fmt.Errorf("%s sort: %w", functionName, compareErr) }
	return nil
}

func listExtremeValue(list, defaultValue, criteria, includeNullsValue Value, context *EvaluationContext, greatest bool, functionName string) (Value, error) {
	if list.Kind() != KindList { return Value{}, fmt.Errorf("%s list: %w", functionName, ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }
	includeNulls, err := listIncludeNulls(includeNullsValue)
	if err != nil { return Value{}, fmt.Errorf("%s includeNulls: %w", functionName, err) }
	if criteria.Kind() != KindNull && criteria.Kind() != KindFunction { return Value{}, fmt.Errorf("%s comparisonCriteria must be a key-selector function or null", functionName) }
	iterator, err := NewListIterator(list, context)
	if err != nil { return Value{}, fmt.Errorf("%s: %w", functionName, err) }
	var best listRankedValue
	found := false
	for index := int64(0); ; index++ {
		if err := context.HostContext().Err(); err != nil { return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, err) }
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil { return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, nextErr) }
		if !ok { break }
		if !includeNulls && item.Kind() == KindNull { continue }
		key := item
		if criteria.Kind() == KindFunction && item.Kind() != KindNull {
			key, err = invokeMFunction(criteria, []Value{item}, context)
			if err != nil { return Value{}, fmt.Errorf("%s comparisonCriteria item %d: %w", functionName, index, err) }
		}
		candidate := listRankedValue{item:item, key:key, index:index}
		if !found { best, found = candidate, true; continue }
		comparison, compareErr := compareListRankedValues(candidate, best, functionName)
		if compareErr != nil { return Value{}, compareErr }
		if (greatest && comparison > 0) || (!greatest && comparison < 0) { best = candidate }
	}
	if !found { return defaultValue, nil }
	return best.item, nil
}

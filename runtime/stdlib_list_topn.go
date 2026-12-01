package runtime

import (
	"fmt"
)

// listTopNValue selects the N greatest or least values while retaining stable
// encounter order for equal values. Memory use is O(N), not O(input length).
func listTopNValue(list, countValue, criteria Value, context *EvaluationContext, greatest bool, functionName string) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", functionName, ErrTypeMismatch)
	}
	count, err := standardListCount(countValue, functionName+" count")
	if err != nil { return Value{}, err }
	if count == 0 { return ListValue(), nil }
	if context == nil { context = NewEvaluationContext() }
	if criteria.Kind() != KindNull && criteria.Kind() != KindFunction {
		return Value{}, fmt.Errorf("%s comparisonCriteria must be a function or null", functionName)
	}
	iterator, err := NewListIterator(list, context)
	if err != nil { return Value{}, fmt.Errorf("%s: %w", functionName, err) }
	selected := make([]Value, 0, minInt64(count, 1024))
	for index := int64(0); ; index++ {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil { return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, nextErr) }
		if !ok { break }
		position := len(selected)
		for i, existing := range selected {
			comparison, compareErr := compareListTopNValues(item, existing, criteria, context, functionName, index, int64(i))
			if compareErr != nil { return Value{}, compareErr }
			if (greatest && comparison > 0) || (!greatest && comparison < 0) {
				position = i
				break
			}
		}
		if int64(position) >= count { continue }
		if int64(len(selected)) < count {
			selected = append(selected, Value{})
		}
		copy(selected[position+1:], selected[position:])
		selected[position] = item
	}
	return ListValue(selected...), nil
}

func compareListTopNValues(left, right, criteria Value, context *EvaluationContext, functionName string, leftIndex, rightIndex int64) (int, error) {
	if criteria.Kind() == KindFunction {
		result, err := invokeMFunction(criteria, []Value{left, right}, context)
		if err != nil { return 0, fmt.Errorf("%s comparison %d/%d: %w", functionName, leftIndex, rightIndex, err) }
		number, ok := result.Number()
		if !ok || !number.IsInt() || !number.Num().IsInt64() {
			return 0, fmt.Errorf("%s comparison function must return an integer (-1, 0, or 1)", functionName)
		}
		value := number.Num().Int64()
		if value < -1 || value > 1 {
			return 0, fmt.Errorf("%s comparison function returned %d; expected -1, 0, or 1", functionName, value)
		}
		return int(value), nil
	}
	if left.Kind() == KindNull {
		if right.Kind() == KindNull { return 0, nil }
		return -1, nil
	}
	if right.Kind() == KindNull { return 1, nil }
	if left.Kind() != right.Kind() {
		return 0, fmt.Errorf("%s cannot compare %s with %s", functionName, left.Kind(), right.Kind())
	}
	switch left.Kind() {
	case KindNumber:
		a, _ := left.Number()
		b, _ := right.Number()
		return a.Cmp(b), nil
	case KindText:
		a, _ := left.Text()
		b, _ := right.Text()
		switch { case a < b: return -1, nil; case a > b: return 1, nil; default: return 0, nil }
	case KindLogical:
		a, _ := left.Logical()
		b, _ := right.Logical()
		if a == b { return 0, nil }
		if !a { return -1, nil }
		return 1, nil
	default:
		return 0, fmt.Errorf("%s cannot order values of kind %s without comparisonCriteria", functionName, left.Kind())
	}
}

func minInt64(value, maximum int64) int {
	if value < maximum { return int(value) }
	return int(maximum)
}

package runtime

import (
	"errors"
	"fmt"
)

// listPositionOfAnyValue returns positions of source items matching any
// requested value. Requested values and their equation keys are prepared once.
func listPositionOfAnyValue(list, values, occurrence, equationCriteria Value, context *EvaluationContext) (result Value, resultErr error) {
	const operation = "List.PositionOfAny"
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", operation, ErrTypeMismatch)
	}
	if values.Kind() != KindList {
		return Value{}, fmt.Errorf("%s values: %w", operation, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	mode := int64(0)
	if occurrence.Kind() != KindNull {
		number, ok := occurrence.Number()
		if !ok || !number.IsInt() || !number.Num().IsInt64() {
			return Value{}, fmt.Errorf("%s occurrence must be Occurrence.First, Occurrence.Last, or Occurrence.All", operation)
		}
		mode = number.Num().Int64()
	}
	if mode < 0 || mode > 2 {
		return Value{}, fmt.Errorf("%s unsupported occurrence %d", operation, mode)
	}
	keySelector, comparer, err := listEquationCriteriaFunctions(equationCriteria, context, operation)
	if err != nil {
		return Value{}, err
	}
	wanted, err := values.ListWithContext(context)
	if err != nil {
		return Value{}, fmt.Errorf("%s values: %w", operation, err)
	}
	if len(wanted) == 0 {
		// No source element can match an empty target set. Do not force a
		// potentially expensive or failing lazy source merely to rediscover it.
		return NumberFromInt64(-1), nil
	}

	// Compute each target key exactly once. This avoids repeatedly invoking a
	// potentially expensive or stateful selector for every source/target pair.
	wantedKeys := make([]Value, len(wanted))
	for i, target := range wanted {
		wantedKeys[i], err = listSelectEquationKey(target, keySelector, context, operation)
		if err != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", operation, i, err)
		}
	}

	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", operation, err)
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s source iterator close: %w", operation, closeErr))
		}
	}()

	var last int64 = -1
	var matches []Value
	for index := int64(0); ; index++ {
		candidate, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", operation, index, nextErr)
		}
		if !ok {
			if last < 0 && len(matches) == 0 {
				return NumberFromInt64(-1), nil
			}
			switch mode {
			case 0, 1:
				return NumberFromInt64(last), nil
			default:
				return Value{kind: KindList, list: matches}, nil
			}
		}

		candidateKey, selectErr := listSelectEquationKey(candidate, keySelector, context, operation)
		if selectErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", operation, index, selectErr)
		}
		matched := false
		for valueIndex, targetKey := range wantedKeys {
			equal, compareErr := listCompareEquationKeys(candidateKey, targetKey, comparer, context, operation, true)
			if compareErr != nil {
				return Value{}, fmt.Errorf("%s item %d comparison with values item %d: %w", operation, index, valueIndex, compareErr)
			}
			if equal {
				matched = true
				break
			}
		}
		if matched {
			switch mode {
			case 0:
				return NumberFromInt64(index), nil
			case 1:
				last = index
			case 2:
				if err := reserveListOutputBytes(context, 1, operation); err != nil {
					return Value{}, err
				}
				matches = append(matches, NumberFromInt64(index))
			}
		}
	}
}

package runtime

import (
	"errors"
	"fmt"
)

// listPositionOfValue finds the first item matching value under the same
// equation-criteria forms used by List.Contains. It remains iterator-backed
// and returns -1 when no item matches.
func listPositionOfValue(list, value, occurrence, equationCriteria Value, context *EvaluationContext) (result Value, resultErr error) {
	const operation = "List.PositionOf"
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", operation, ErrTypeMismatch)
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
			switch mode {
			case 0:
				if last < 0 { return NumberFromInt64(-1), nil }
				return NumberFromInt64(last), nil
			case 1:
				if last < 0 { return NumberFromInt64(-1), nil }
				return NumberFromInt64(last), nil
			default:
				if len(matches) == 0 { return NumberFromInt64(-1), nil }
				return Value{kind: KindList, list: matches}, nil
			}
		}

		left, right := candidate, value
		if keySelector.Kind() == KindFunction {
			left, err = invokeHostFunction(keySelector, []Value{candidate}, context)
			if err == nil {
				if cancelErr := context.HostContext().Err(); cancelErr != nil {
					err = cancelErr
				} else {
					right, err = invokeHostFunction(keySelector, []Value{value}, context)
				}
			}
			if err != nil {
				return Value{}, fmt.Errorf("%s item %d key selection: %w", operation, index, err)
			}
		}

		equal := false
		if comparer.Kind() == KindFunction {
			var comparison Value
			comparison, err = invokeHostFunction(comparer, []Value{left, right}, context)
			if err == nil {
				if logical, ok := comparison.Logical(); ok {
					equal = logical
				} else {
					var sign int
					sign, err = comparisonResultSign(comparison, operation)
					equal = sign == 0
				}
			}
		} else {
			equal, err = valuesEqualWithContext(left, right, context)
		}
		if err != nil {
			return Value{}, fmt.Errorf("%s item %d comparison: %w", operation, index, err)
		}
		if err := context.HostContext().Err(); err != nil {
			return Value{}, err
		}
		if equal {
			switch mode {
			case 0:
				return NumberFromInt64(index), nil
			case 1:
				last = index
			case 2:
				if err := reserveListOutputBytes(context, 1, operation); err != nil { return Value{}, err }
				matches = append(matches, NumberFromInt64(index))
			}
		}
	}
}

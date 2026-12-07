package runtime

import "fmt"

// listValuesEqualWithCriteria applies a parsed equation criteria to two values.
// Position APIs accept logical equality predicates as well as three-way
// comparers; membership APIs retain their stricter three-way comparer contract.
func listValuesEqualWithCriteria(left, right, keySelector, comparer Value, context *EvaluationContext, operation string, allowLogicalComparer bool) (bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	var err error
	if keySelector.Kind() == KindFunction {
		left, err = invokeHostFunction(keySelector, []Value{left}, context)
		if err != nil {
			return false, fmt.Errorf("%s key selection (left): %w", operation, err)
		}
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		right, err = invokeHostFunction(keySelector, []Value{right}, context)
		if err != nil {
			return false, fmt.Errorf("%s key selection (right): %w", operation, err)
		}
	}
	equal := false
	if comparer.Kind() == KindFunction {
		var comparison Value
		comparison, err = invokeHostFunction(comparer, []Value{left, right}, context)
		if err != nil {
			return false, err
		}
		if allowLogicalComparer {
			if logical, ok := comparison.Logical(); ok {
				equal = logical
			} else {
				var sign int
				sign, err = comparisonResultSign(comparison, operation)
				equal = sign == 0
			}
		} else {
			var sign int
			sign, err = comparisonResultSign(comparison, operation)
			equal = sign == 0
		}
	} else {
		equal, err = valuesEqualWithContext(left, right, context)
	}
	if err != nil {
		return false, err
	}
	if err := context.HostContext().Err(); err != nil {
		return false, err
	}
	return equal, nil
}

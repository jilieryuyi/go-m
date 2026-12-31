package runtime

import "fmt"

// listSelectEquationKey applies the unary key selector, when present.
func listSelectEquationKey(value, keySelector Value, context *EvaluationContext, operation string) (Value, error) {
	if keySelector.Kind() != KindFunction {
		return value, nil
	}
	selected, err := invokeHostFunctionWithBudgetedArg(keySelector, value, context, operation+" key selector")
	if err != nil {
		return Value{}, fmt.Errorf("%s key selection: %w", operation, err)
	}
	if err := context.HostContext().Err(); err != nil {
		return Value{}, err
	}
	return selected, nil
}

// listCompareEquationKeys compares values after any key selection has already
// happened. Position APIs may accept logical equality predicates.
func listCompareEquationKeys(left, right, comparer Value, context *EvaluationContext, operation string, allowLogicalComparer bool) (bool, error) {
	equal := false
	var err error
	if comparer.Kind() == KindFunction {
		var comparison Value
		comparison, err = invokeHostFunctionWithBudgetedArgs2(comparer, left, right, context, operation+" comparer")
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

// listValuesEqualWithCriteria applies key selection and comparison to a pair.
func listValuesEqualWithCriteria(left, right, keySelector, comparer Value, context *EvaluationContext, operation string, allowLogicalComparer bool) (bool, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	leftKey, err := listSelectEquationKey(left, keySelector, context, operation)
	if err != nil {
		return false, fmt.Errorf("%s left operand: %w", operation, err)
	}
	rightKey, err := listSelectEquationKey(right, keySelector, context, operation)
	if err != nil {
		return false, fmt.Errorf("%s right operand: %w", operation, err)
	}
	return listCompareEquationKeys(leftKey, rightKey, comparer, context, operation, allowLogicalComparer)
}

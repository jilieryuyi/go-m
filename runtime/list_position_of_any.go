package runtime

import (
	"fmt"
)

// listPositionOfAnyValue returns positions of source items matching any
// requested value. Requested values and their equation keys are prepared once.
func listPositionOfAnyValue(list, values, occurrence, equationCriteria Value, context *EvaluationContext) (Value, error) {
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
	mode, err := listPositionOccurrence(occurrence, operation)
	if err != nil {
		return Value{}, err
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
		return NumberFromInt64(-1), nil
	}

	wantedKeys := make([]Value, len(wanted))
	for i, target := range wanted {
		wantedKeys[i], err = listSelectEquationKey(target, keySelector, context, operation)
		if err != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", operation, i, err)
		}
	}
	return listScanMatchingPositions(list, mode, operation, context, func(candidate Value) (bool, error) {
		candidateKey, err := listSelectEquationKey(candidate, keySelector, context, operation)
		if err != nil {
			return false, err
		}
		for i, targetKey := range wantedKeys {
			equal, compareErr := listCompareEquationKeys(candidateKey, targetKey, comparer, context, operation, true)
			if compareErr != nil {
				return false, fmt.Errorf("comparison with values item %d: %w", i, compareErr)
			}
			if equal {
				return true, nil
			}
		}
		return false, nil
	})
}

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
	allScalarKeys := comparer.Kind() != KindFunction
	for i, target := range wanted {
		wantedKeys[i], err = listSelectEquationKey(target, keySelector, context, operation)
		if err != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", operation, i, err)
		}
		if _, ok := scalarListValueKey(wantedKeys[i]); !ok {
			allScalarKeys = false
		}
	}

	// Scalar equality is fully represented by scalarListValueKey. Build the
	// existing budget-aware set index once instead of comparing every source
	// item against every requested value. Composite keys and custom comparers
	// retain the ordered structural-comparison path below.
	if allScalarKeys {
		index := &listValueSet{}
		for i, key := range wantedKeys {
			if err := index.addWithContext(key, context, fmt.Sprintf("%s values item %d", operation, i)); err != nil {
				return Value{}, err
			}
		}
		return listScanMatchingPositions(list, mode, operation, context, func(candidate Value) (bool, error) {
			cursor := 0
			return index.contains(candidate, context, &cursor)
		})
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

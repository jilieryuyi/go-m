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
	mode, err := listPositionOccurrence(occurrence, operation)
	if err != nil {
		return Value{}, err
	}
	keySelector, comparer, err := listEquationCriteriaFunctions(equationCriteria, context, operation)
	if err != nil {
		return Value{}, err
	}

	// Prepare selected keys directly from the iterator. This avoids holding
	// both a materialized values slice and a second key slice at the same time.
	// Every replacement backing array is reserved before allocation.
	requested, err := NewListIterator(values, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s values: %w", operation, err)
	}
	defer func() {
		if closeErr := requested.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s values iterator close: %w", operation, closeErr))
		}
	}()

	wantedKeys := make([]Value, 0)
	allScalarKeys := comparer.Kind() != KindFunction
	for itemIndex := int64(0); ; itemIndex++ {
		target, ok, nextErr := requested.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", operation, itemIndex, nextErr)
		}
		if !ok {
			break
		}
		key, selectErr := listSelectEquationKey(target, keySelector, context, operation)
		if selectErr != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", operation, itemIndex, selectErr)
		}
		if _, scalar := scalarListValueKey(key); !scalar {
			allScalarKeys = false
		}

		growthBytes, nextCapacity, growthErr := listValueSetSliceGrowthBytes(len(wantedKeys), cap(wantedKeys))
		if growthErr != nil {
			return Value{}, fmt.Errorf("%s values index capacity: %w", operation, growthErr)
		}
		if growthBytes != 0 {
			if reserveErr := context.consumeBytes(growthBytes); reserveErr != nil {
				return Value{}, fmt.Errorf("%s values index allocation: %w", operation, reserveErr)
			}
			grown := make([]Value, len(wantedKeys), nextCapacity)
			copy(grown, wantedKeys)
			wantedKeys = grown
		}
		wantedKeys = append(wantedKeys, key)
	}
	if len(wantedKeys) == 0 {
		return NumberFromInt64(-1), nil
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

package runtime

import (
	"fmt"
)

// listPositionOfValue returns the requested matching position(s).
func listPositionOfValue(list, value, occurrence, equationCriteria Value, context *EvaluationContext) (Value, error) {
	const operation = "List.PositionOf"
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", operation, ErrTypeMismatch)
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
	return listScanMatchingPositions(list, mode, operation, context, func(candidate Value) (bool, error) {
		return listValuesEqualWithCriteria(candidate, value, keySelector, comparer, context, operation, true)
	})
}

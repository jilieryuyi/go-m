package runtime

import (
	"errors"
	"fmt"
)

// listContainsValuesValue checks whether all or any requested values occur in
// a source list. Both dimensions are traversed lazily and preserve M equality.
func listContainsValuesValue(list, values, equationCriteria Value, context *EvaluationContext, all bool) (result Value, resultErr error) {
	name := "List.ContainsAny"
	if all {
		name = "List.ContainsAll"
	}
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("%s list: %w", name, ErrTypeMismatch)
	}
	if values.Kind() != KindList {
		return Value{}, fmt.Errorf("%s values: %w", name, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	comparerArity := 0
	if equationCriteria.Kind() == KindFunction {
		var err error
		comparerArity, err = matchingFunctionArity(equationCriteria)
		if err != nil {
			return Value{}, fmt.Errorf("%s equationCriteria: %w", name, err)
		}
		if comparerArity != 1 && comparerArity != 2 {
			return Value{}, fmt.Errorf("%s equationCriteria must accept one or two arguments", name)
		}
	} else if equationCriteria.Kind() != KindNull && equationCriteria.IsValid() {
		return Value{}, fmt.Errorf("%s equationCriteria must be a function or null", name)
	}

	requested, err := NewListIterator(values, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s values: %w", name, err)
	}
	defer func() {
		if closeErr := requested.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s values iterator close: %w", name, closeErr))
		}
	}()

	for index := int64(0); ; index++ {
		value, ok, nextErr := requested.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", name, index, nextErr)
		}
		if !ok {
			return LogicalValue(all), nil
		}
		found, findErr := listContainsValueWithCriteria(list, value, equationCriteria, comparerArity, context, name)
		if findErr != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", name, index, findErr)
		}
		if all && !found {
			return LogicalValue(false), nil
		}
		if !all && found {
			return LogicalValue(true), nil
		}
	}
}

// listContainsValueWithCriteria performs one membership probe without
// materializing the source. A unary equation criteria is treated as a key
// selector; a binary criteria is a logical equality predicate.
func listContainsValueWithCriteria(list, wanted, equationCriteria Value, comparerArity int, context *EvaluationContext, operation string) (found bool, resultErr error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s source iterator close: %w", operation, closeErr))
		}
	}()

	var wantedKey Value
	if comparerArity == 1 {
		wantedKey, err = invokeHostFunction(equationCriteria, []Value{wanted}, context)
		if err != nil {
			return false, fmt.Errorf("equationCriteria key selector (lookup value): %w", err)
		}
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
	}

	for index := int64(0); ; index++ {
		candidate, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return false, fmt.Errorf("source item %d: %w", index, nextErr)
		}
		if !ok {
			return false, nil
		}

		var equal bool
		switch comparerArity {
		case 0:
			equal, err = valuesEqualWithContext(candidate, wanted, context)
		case 1:
			var key Value
			key, err = invokeHostFunction(equationCriteria, []Value{candidate}, context)
			if err == nil {
				equal, err = valuesEqualWithContext(key, wantedKey, context)
			}
		case 2:
			var compared Value
			compared, err = invokeHostFunction(equationCriteria, []Value{candidate, wanted}, context)
			if err == nil {
				equal, _ = compared.Logical()
				if compared.Kind() != KindLogical {
					err = fmt.Errorf("equationCriteria comparer must return a logical value")
				}
			}
		}
		if err != nil {
			return false, fmt.Errorf("source item %d comparison: %w", index, err)
		}
		if err := context.HostContext().Err(); err != nil {
			return false, err
		}
		if equal {
			return true, nil
		}
	}
}

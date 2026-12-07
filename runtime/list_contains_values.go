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

	keySelector, comparer, err := listEquationCriteriaFunctions(equationCriteria, context, name)
	if err != nil {
		return Value{}, err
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

	// A plain eager scalar source can be indexed once. Delay construction
	// until the first requested value so empty ContainsAll/ContainsAny inputs
	// preserve their identity result without touching the source or its budget.
	var scalarIndex *listValueSet
	scalarIndexReady := false
	plainEagerSource := list.list != nil || (list.lazyList == nil && list.listRange == nil &&
		list.listView == nil && list.listConcat == nil && list.listZip == nil && list.listGenerator == nil)
	defaultEquality := keySelector.Kind() != KindFunction && comparer.Kind() != KindFunction

	for index := int64(0); ; index++ {
		value, ok, nextErr := requested.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s values item %d: %w", name, index, nextErr)
		}
		if !ok {
			return LogicalValue(all), nil
		}
		var found bool
		var findErr error
		if defaultEquality && plainEagerSource {
			if _, scalar := scalarListValueKey(value); scalar {
				if !scalarIndexReady {
					scalarIndexReady = true
					allScalar := true
					for _, candidate := range list.list {
						if _, ok := scalarListValueKey(candidate); !ok {
							allScalar = false
							break
						}
					}
					if allScalar {
						candidateIndex := &listValueSet{}
						for sourceIndex, candidate := range list.list {
							if err := candidateIndex.addWithContext(candidate, context, fmt.Sprintf("%s source index item %d", name, sourceIndex)); err != nil {
								findErr = err
								break
							}
						}
						if findErr == nil {
							scalarIndex = candidateIndex
						}
					}
				}
				if findErr == nil && scalarIndex != nil {
					cursor := 0
					found, findErr = scalarIndex.contains(value, context, &cursor)
				} else if findErr == nil {
					found, findErr = listContainsValueWithCriteria(list, value, keySelector, comparer, context, name)
				}
			} else {
				found, findErr = listContainsValueWithCriteria(list, value, keySelector, comparer, context, name)
			}
		} else {
			found, findErr = listContainsValueWithCriteria(list, value, keySelector, comparer, context, name)
		}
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

func listEquationCriteriaFunctions(equationCriteria Value, context *EvaluationContext, operation string) (keySelector, comparer Value, resultErr error) {
	switch equationCriteria.Kind() {
	case KindNull, KindInvalid:
		// The default equation is structural M equality.
	case KindFunction:
		arity, err := matchingFunctionArity(equationCriteria)
		if err != nil {
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria: %w", operation, err)
		}
		switch arity {
		case 1:
			keySelector = equationCriteria
		case 2:
			comparer = equationCriteria
		default:
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria function must accept one or two arguments", operation)
		}
	case KindList:
		// The criteria tuple has a fixed arity of two. Read at most three
		// elements through an iterator rather than materializing an arbitrary
		// generated list into a temporary []Value.
		iterator, err := NewListIterator(equationCriteria, context)
		if err != nil {
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria: %w", operation, err)
		}
		defer func() {
			if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
				resultErr = errors.Join(resultErr, fmt.Errorf("%s equationCriteria iterator close: %w", operation, closeErr))
			}
		}()
		var parts [2]Value
		for index := 0; index < 3; index++ {
			part, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return Value{}, Value{}, fmt.Errorf("%s equationCriteria item %d: %w", operation, index, nextErr)
			}
			if !ok {
				break
			}
			if index == 2 {
				return Value{}, Value{}, fmt.Errorf("%s equationCriteria list must contain exactly two functions", operation)
			}
			parts[index] = part
		}
		// A third read distinguishes a two-item list from a one-item list.
		if parts[0].Kind() != KindFunction || parts[1].Kind() != KindFunction {
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria list must contain a key selector and comparer function", operation)
		}
		keyArity, err := matchingFunctionArity(parts[0])
		if err != nil || keyArity != 1 {
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria key selector must accept one argument", operation)
		}
		comparerArity, err := matchingFunctionArity(parts[1])
		if err != nil || comparerArity != 2 {
			return Value{}, Value{}, fmt.Errorf("%s equationCriteria comparer must accept two arguments", operation)
		}
		keySelector, comparer = parts[0], parts[1]
	default:
		return Value{}, Value{}, fmt.Errorf("%s equationCriteria must be a function, a two-function list, or null", operation)
	}

	return keySelector, comparer, nil
}

// listContainsSingleValue implements List.Contains with the same equation
// criteria forms as the all/any membership functions.
func listContainsSingleValue(list, value, equationCriteria Value, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Contains list: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	keySelector, comparer, err := listEquationCriteriaFunctions(equationCriteria, context, "List.Contains")
	if err != nil {
		return Value{}, err
	}
	found, err := listContainsValueWithCriteria(list, value, keySelector, comparer, context, "List.Contains")
	if err != nil {
		return Value{}, err
	}
	return LogicalValue(found), nil
}

// listContainsValueWithCriteria performs one membership probe without
// materializing the source. A unary function selects keys; a binary comparer
// returns the three-way ordering value -1, 0, or 1.
func listContainsValueWithCriteria(list, wanted, keySelector, comparer Value, context *EvaluationContext, operation string) (found bool, resultErr error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := iterator.Close(); closeErr != nil && !errors.Is(resultErr, closeErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("%s source iterator close: %w", operation, closeErr))
		}
	}()

	for index := int64(0); ; index++ {
		candidate, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return false, fmt.Errorf("source item %d: %w", index, nextErr)
		}
		if !ok {
			return false, nil
		}

		equal, compareErr := listValuesEqualWithCriteria(candidate, wanted, keySelector, comparer, context, operation, false)
		if compareErr != nil {
			return false, fmt.Errorf("source item %d comparison: %w", index, compareErr)
		}

		if equal {
			return true, nil
		}
	}
}

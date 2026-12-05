package runtime

import "fmt"

// listSetFilterListsValue delays reading the outer argument list until the
// consumer requests its first result. At that point all later inputs are
// prepared as membership indexes, while the first input remains streamed.
// This preserves call-construction laziness for ordinary lists whose elements
// are represented by thunks (not only lists backed by a generator).
func listSetFilterListsValue(lists Value, context *EvaluationContext, operation string) (Value, error) {
	if lists.Kind() != KindList {
		return Value{}, fmt.Errorf("List.%s: %w", operation, ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	outer, err := NewListIterator(lists, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.%s: %w", operation, err)
	}

	var initialized bool
	var delegate *ListIterator
	var result Value
	var outerIndex int64
	var first Value
	var remaining []Value
	var initializeErr error

	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if !initialized {
			for {
				candidate, ok, nextErr := outer.NextWithContext(callContext)
				if nextErr != nil {
					return Value{}, false, fmt.Errorf("List.%s input %d: %w", operation, outerIndex, nextErr)
				}
				if !ok {
					break
				}
				if candidate.Kind() != KindList {
					return Value{}, false, fmt.Errorf("List.%s input %d: %w", operation, outerIndex, ErrTypeMismatch)
				}
				if outerIndex == 0 {
					first = candidate
				} else {
					remaining = append(remaining, candidate)
				}
				outerIndex++
			}
			initialized = true
			if outerIndex == 0 {
				result = ListValue()
			} else {
				result, initializeErr = listSetFilterValue(first, remaining, callContext, operation)
				if initializeErr != nil {
					// Retain the outer inputs so a transient membership preparation
					// failure can be retried without re-forcing their source thunks.
					initialized = false
					return Value{}, false, initializeErr
				}
			}
			if result.listGenerator != nil {
				delegate, err = NewListIterator(result, callContext)
				if err != nil {
					initialized = false
					return Value{}, false, err
				}
			}
		}
		if delegate == nil {
			return Value{}, false, nil
		}
		return delegate.NextWithContext(callContext)
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

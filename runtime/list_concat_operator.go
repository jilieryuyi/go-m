package runtime

import "fmt"

// concatListValues concatenates two list operands of the '&' operator. Finite
// segments with known lengths keep the indexed concatenation representation so
// repeated merging does not grow a lookup tree. Generated segments with unknown
// lengths fall back to a streaming generator that reads the left operand to
// exhaustion before starting the right one.
func concatListValues(left, right Value, context *EvaluationContext) (Value, error) {
	if combined, known := listConcatValue([]Value{left, right}); known {
		return combined, nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	var current *ListIterator
	nextSegment := 0
	segments := []Value{left, right}
	generator := &listGeneratorData{}
	generator.next = func(callCtx *EvaluationContext, _ int64) (Value, bool, error) {
		if callCtx == nil {
			callCtx = NewEvaluationContext()
		}
		for {
			if current != nil {
				item, ok, nextErr := current.NextWithContext(callCtx)
				if nextErr != nil {
					if isTransientEvaluationError(nextErr) {
						return Value{}, false, nextErr
					}
					return Value{}, false, finishListStreamIterator(&current, nextErr, "'&' left operand")
				}
				if ok {
					return item, true, nil
				}
				if closeErr := finishListStreamIterator(&current, nil, "'&' operand"); closeErr != nil {
					return Value{}, false, closeErr
				}
			}
			if nextSegment >= len(segments) {
				return Value{}, false, nil
			}
			segment := segments[nextSegment]
			nextSegment++
			iterator, iteratorErr := NewListIterator(segment, callCtx)
			if iteratorErr != nil {
				return Value{}, false, fmt.Errorf("'&' requires list operands: %w", iteratorErr)
			}
			current = iterator
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

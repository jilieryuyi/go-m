package runtime

import (
	"fmt"
)

// listRangeValue implements List.Range. A non-negative offset is served by a
// lazy iterator so constructing a prefix/range does not force the source tail.
// Negative offsets are relative to the end and therefore require cardinality.
func listRangeValue(list, offsetValue, countValue Value, hasCount bool, context *EvaluationContext) (Value, error) {
	if list.Kind() != KindList {
		return Value{}, fmt.Errorf("List.Range list: %w", ErrTypeMismatch)
	}
	offset, err := listSignedIntegerArgument(offsetValue, "List.Range offset")
	if err != nil {
		return Value{}, err
	}
	var count int64 = -1
	if hasCount && countValue.Kind() != KindNull {
		count, err = listCountArgument(countValue, "List.Range count")
		if err != nil {
			return Value{}, err
		}
	}

	if count == 0 {
		return ListValue(), nil
	}
	if offset == 0 && count < 0 {
		return list, nil
	}

		if offset < 0 {
		items, materializeErr := listItemsForOwnedOutput(list, context)
		if materializeErr != nil {
			return Value{}, fmt.Errorf("List.Range: %w", materializeErr)
		}
		start := int64(len(items)) + offset
		if start < 0 {
			start = 0
		}
		if start > int64(len(items)) {
			start = int64(len(items))
		}
		end := int64(len(items))
		if count >= 0 && count < end-start {
			end = start + count
		}
		if err := reserveListOutputBytes(context, end-start, "List.Range"); err != nil {
			return Value{}, err
		}
		out := make([]Value, int(end-start))
		copy(out, items[int(start):int(end)])
		return listValueOwned(out), nil
	}

	// A known-length source can be windowed without iterating: jumping to the
	// offset must not evaluate the skipped prefix.
	if length, known := list.ListLength(); known {
		start := offset
		if start > length {
			start = length
		}
		remaining := length - start
		if count >= 0 && count < remaining {
			remaining = count
		}
		if err := reserveListOutputBytes(context, remaining, "List.Range"); err != nil {
			return Value{}, err
		}
		return listSliceView(list, start, remaining), nil
	}

	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.Range: %w", err)
	}
	skip := offset
	var emitted int64
	var pending Value
	hasPending := false
	finished := false
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if finished {
			return Value{}, false, nil
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if count >= 0 && emitted >= count {
			finished = true
			return Value{}, false, finishListStreamIterator(&iterator, nil, "List.Range")
		}
		for skip > 0 {
			_, ok, nextErr := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(callContext)
			if nextErr != nil {
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, nextErr
				}
				finished = true
				return Value{}, false, finishListStreamIterator(&iterator, nextErr, "List.Range")
			}
			if !ok {
				finished = true
				return Value{}, false, finishListStreamIterator(&iterator, nil, "List.Range")
			}
			skip--
		}
		if !hasPending {
			item, ok, nextErr := iterator.NextWithContextCommitCallbackResultWithoutCacheCharge(callContext)
			if nextErr != nil {
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, nextErr
				}
				finished = true
				return Value{}, false, finishListStreamIterator(&iterator, nextErr, "List.Range")
			}
			if !ok {
				finished = true
				return Value{}, false, finishListStreamIterator(&iterator, nil, "List.Range")
			}
			pending = item
			hasPending = true
		}
		if err := reserveListOutputBytes(callContext, 1, "List.Range"); err != nil {
			return Value{}, false, err
		}
		item := pending
		pending = Value{}
		hasPending = false
		emitted++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

func listSignedIntegerArgument(value Value, name string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%w: %s requires an integer", ErrTypeMismatch, name)
	}
	return number.Num().Int64(), nil
}

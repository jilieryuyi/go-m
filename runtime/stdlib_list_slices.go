package runtime

import (
	"fmt"
	"math/big"
)

// listReverseView returns a lazy reverse view without forcing source elements.
func listReverseView(source Value, length int64) Value {
	if source.listRange != nil {
		if length == 0 { return numericRangeValue(source.listRange.start, 0) }
		delta := new(big.Int).Mul(big.NewInt(length-1), source.listRange.step)
		last := new(big.Int).Add(source.listRange.start, delta)
		step := new(big.Int).Neg(source.listRange.step)
		return numericRangeValueStep(last, step, length)
	}
	return listViewValue(source, length-1, -1, length, nil)
}

// listSliceView returns a lazy view over a contiguous range of a source list.
// Elements are not forced until the returned list item is demanded.
func listSliceView(source Value, start, count int64) Value {
	if source.listRange != nil {
		delta := new(big.Int).Mul(big.NewInt(start), source.listRange.step)
		first := new(big.Int).Add(source.listRange.start, delta)
		return numericRangeValueStep(first, source.listRange.step, count)
	}
	return listViewValue(source, start, 1, count, nil)
}

func listSliceCount(value Value, label string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || number.Sign() < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer", ErrTypeMismatch, label)
	}
	if !number.Num().IsInt64() {
		return 0, fmt.Errorf("%s is too large", label)
	}
	return number.Num().Int64(), nil
}

// listSliceFunctions implements common List slicing operations as lazy views.
func listSliceFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.FirstN", []string{"list", "countOrCondition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.FirstN expects a list", ErrTypeMismatch) }
			if a[1].Kind() == KindFunction { return listFirstNCondition(a[0], a[1], ctx) }
			count, err := listSliceCount(a[1], "List.FirstN count")
			if err != nil { return Value{}, err }
			if count == 0 { return ListValue(), nil }
			if a[0].listGenerator != nil {
				iterator, err := NewListIterator(a[0], ctx); if err != nil { return Value{}, err }
				generator := &listGeneratorData{}
				generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
					if index >= count { return Value{}, false, nil }
					value, ok, nextErr := iterator.NextWithContext(callCtx)
					return value, ok, nextErr
				}
				return Value{kind:KindList, listGenerator:generator}, nil
			}
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.FirstN expects a list", ErrTypeMismatch) }
			if count > length { count = length }
			return listSliceView(a[0], 0, count), nil
		}),
		stdlibFunction("List.Take", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.Take expects a list", ErrTypeMismatch) }
			count, err := listSliceCount(a[1], "List.Take count")
			if err != nil { return Value{}, err }
			if count == 0 { return ListValue(), nil }
			if a[0].listGenerator != nil {
				iterator, err := NewListIterator(a[0], ctx)
				if err != nil { return Value{}, err }
				generator := &listGeneratorData{}
				generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
					if index >= count { return Value{}, false, nil }
					return iterator.NextWithContext(callCtx)
				}
				return Value{kind: KindList, listGenerator: generator}, nil
			}
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.Take expects a list", ErrTypeMismatch) }
			if count > length { count = length }
			return listSliceView(a[0], 0, count), nil
		}),
		stdlibFunction("List.LastN", []string{"list", "countOrCondition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.LastN expects a list", ErrTypeMismatch) }
			if a[1].Kind() == KindFunction { return listLastNCondition(a[0], a[1], ctx) }
			count, err := listSliceCount(a[1], "List.LastN count")
			if err != nil { return Value{}, err }
			if count == 0 { return ListValue(), nil }
			length, err := a[0].ListLengthWithContext(ctx)
			if err != nil { return Value{}, fmt.Errorf("List.LastN length: %w", err) }
			if count > length { count = length }
			return listSliceView(a[0], length-count, count), nil
		}),
		stdlibFunction("List.Skip", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.Skip expects a list", ErrTypeMismatch) }
			count, err := listSliceCount(a[1], "List.Skip count")
			if err != nil { return Value{}, err }
			if count == 0 { return a[0], nil }
			if a[0].listGenerator != nil {
				iterator, err := NewListIterator(a[0], ctx); if err != nil { return Value{}, err }
				generator := &listGeneratorData{}
				var skipped int64
				generator.next = func(callCtx *EvaluationContext, _ int64) (Value, bool, error) {
					for skipped < count {
						_, ok, nextErr := iterator.NextWithContext(callCtx)
						if nextErr != nil { return Value{}, false, nextErr }
						if !ok { skipped = count; return Value{}, false, nil }
						skipped++
					}
					return iterator.NextWithContext(callCtx)
				}
				return Value{kind:KindList, listGenerator:generator}, nil
			}
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.Skip expects a list", ErrTypeMismatch) }
			if count > length { count = length }
			return listSliceView(a[0], count, length-count), nil
		}),
		stdlibFunctionWithOptional("List.Range", []string{"list", "offset", "count"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.Range expects a list", ErrTypeMismatch) }
			offset, err := listSliceCount(a[1], "List.Range offset")
			if err != nil { return Value{}, err }
			hasCount := len(a) > 2 && a[2].Kind() != KindNull
			var count int64
			if hasCount { count, err = listSliceCount(a[2], "List.Range count"); if err != nil { return Value{}, err } }
			if offset == 0 && hasCount && count == 0 { return ListValue(), nil }
			if offset == 0 && !hasCount { return a[0], nil }
			if a[0].listGenerator != nil {
				iterator, err := NewListIterator(a[0], ctx); if err != nil { return Value{}, err }
				generator := &listGeneratorData{}
				var skipped int64
				generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
					for skipped < offset {
						_, ok, nextErr := iterator.NextWithContext(callCtx)
						if nextErr != nil { return Value{}, false, nextErr }
						if !ok { return Value{}, false, fmt.Errorf("List.Range offset %d exceeds list length %d", offset, skipped) }
						skipped++
					}
					if hasCount && index >= count { return Value{}, false, nil }
					return iterator.NextWithContext(callCtx)
				}
				return Value{kind:KindList, listGenerator:generator}, nil
			}
			length, ok := a[0].ListLength()
			if !ok { return Value{}, fmt.Errorf("%w: List.Range expects a list", ErrTypeMismatch) }
			if offset > length { return Value{}, fmt.Errorf("List.Range offset %d exceeds list length %d", offset, length) }
			if !hasCount { count = length-offset } else if count > length-offset { count = length-offset }
			return listSliceView(a[0], offset, count), nil
		}),
	}
}


// listFirstNCondition returns a lazy prefix view. It retains a fetched item
// until its predicate succeeds, so transient predicate/context failures can
// be retried without skipping source values.
func listFirstNCondition(source, predicate Value, context *EvaluationContext) (Value, error) {
	if context == nil { context = NewEvaluationContext() }
	iterator, err := NewListIterator(source, context)
	if err != nil { return Value{}, fmt.Errorf("List.FirstN: %w", err) }
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var stopped bool
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if stopped { return Value{}, false, nil }
		if !hasPending {
			item, ok, nextErr := iterator.NextWithContext(callContext)
			if nextErr != nil { return Value{}, false, fmt.Errorf("List.FirstN item %d: %w", sourceIndex, nextErr) }
			if !ok { stopped = true; return Value{}, false, nil }
			pending, hasPending = item, true
		}
		result, callErr := invokeHostFunction(predicate, []Value{pending}, callContext)
		if callErr != nil { return Value{}, false, fmt.Errorf("List.FirstN predicate item %d: %w", sourceIndex, callErr) }
		keep, valid := result.Logical()
		if !valid { return Value{}, false, fmt.Errorf("%w: List.FirstN condition must return logical", ErrTypeMismatch) }
		item := pending
		pending, hasPending = Value{}, false
		if !keep { stopped = true; return Value{}, false, nil }
		sourceIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listLastNCondition scans backward and returns the trailing run for which
// the condition remains true. A dynamic source must be completed to determine
// its final item; known-length sources only force the tested suffix.
func listLastNCondition(source, predicate Value, context *EvaluationContext) (Value, error) {
	if context == nil { context = NewEvaluationContext() }
	length, err := source.ListLengthWithContext(context)
	if err != nil { return Value{}, fmt.Errorf("List.LastN length: %w", err) }
	start := length
	for index := length-1; index >= 0; index-- {
		item, itemErr := source.ListItem(context, index)
		if itemErr != nil { return Value{}, fmt.Errorf("List.LastN item %d: %w", index, itemErr) }
		result, callErr := invokeHostFunction(predicate, []Value{item}, context)
		if callErr != nil { return Value{}, fmt.Errorf("List.LastN predicate item %d: %w", index, callErr) }
		keep, valid := result.Logical()
		if !valid { return Value{}, fmt.Errorf("%w: List.LastN condition must return logical", ErrTypeMismatch) }
		if !keep { break }
		start = index
	}
	return listSliceView(source, start, length-start), nil
}

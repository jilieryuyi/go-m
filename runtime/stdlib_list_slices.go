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
					if index >= count {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.FirstN"); closeErr != nil { return Value{}, false, closeErr }
						return Value{}, false, nil
					}
					value, ok, nextErr := iterator.NextWithContext(callCtx)
					if nextErr != nil {
						wrapped := fmt.Errorf("List.FirstN item %d: %w", index, nextErr)
						if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
						return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.FirstN")
					}
					if !ok {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.FirstN"); closeErr != nil { return Value{}, false, closeErr }
					}
					return value, ok, nil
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
					if index >= count {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.Take"); closeErr != nil { return Value{}, false, closeErr }
						return Value{}, false, nil
					}
					value, ok, nextErr := iterator.NextWithContext(callCtx)
					if nextErr != nil {
						wrapped := fmt.Errorf("List.Take item %d: %w", index, nextErr)
						if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
						return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Take")
					}
					if !ok {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.Take"); closeErr != nil { return Value{}, false, closeErr }
					}
					return value, ok, nil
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
			return listLastNCountView(a[0], count, ctx), nil
		}),
		stdlibFunctionWithOptional("List.RemoveFirstN", []string{"list", "countOrCondition"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.RemoveFirstN expects a list", ErrTypeMismatch) }
			if len(a) > 1 && a[1].Kind() == KindFunction { return listSkipCondition(a[0], a[1], ctx, "List.RemoveFirstN") }
			count := int64(1)
			var err error
			if len(a) > 1 && a[1].Kind() != KindNull { count, err = listSliceCount(a[1], "List.RemoveFirstN count"); if err != nil { return Value{}, err } }
			return listSkipCountView(a[0], count, ctx, "List.RemoveFirstN")
		}),
		stdlibFunctionWithOptional("List.RemoveLastN", []string{"list", "countOrCondition"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.RemoveLastN expects a list", ErrTypeMismatch) }
			if len(a) > 1 && a[1].Kind() == KindFunction { return listRemoveLastNCondition(a[0], a[1], ctx) }
			count := int64(1)
			var err error
			if len(a) > 1 && a[1].Kind() != KindNull { count, err = listSliceCount(a[1], "List.RemoveLastN count"); if err != nil { return Value{}, err } }
			return listRemoveLastNCountView(a[0], count, ctx)
		}),
		stdlibFunctionWithOptional("List.Skip", []string{"list", "countOrCondition"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("%w: List.Skip expects a list", ErrTypeMismatch) }
			if len(a) > 1 && a[1].Kind() == KindFunction { return listSkipCondition(a[0], a[1], ctx, "List.Skip") }
			count := int64(1)
			var err error
			if len(a) > 1 && a[1].Kind() != KindNull { count, err = listSliceCount(a[1], "List.Skip count"); if err != nil { return Value{}, err } }
			return listSkipCountView(a[0], count, ctx, "List.Skip")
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
						if nextErr != nil {
							wrapped := fmt.Errorf("List.Range skip item %d: %w", skipped, nextErr)
							if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
							return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Range")
						}
						if !ok {
							wrapped := fmt.Errorf("List.Range offset %d exceeds list length %d", offset, skipped)
							return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Range")
						}
						skipped++
					}
					if hasCount && index >= count {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.Range"); closeErr != nil { return Value{}, false, closeErr }
						return Value{}, false, nil
					}
					value, ok, nextErr := iterator.NextWithContext(callCtx)
					if nextErr != nil {
						wrapped := fmt.Errorf("List.Range item %d: %w", skipped+index, nextErr)
						if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
						return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.Range")
					}
					if !ok {
						if closeErr := finishListStreamIterator(&iterator, nil, "List.Range"); closeErr != nil { return Value{}, false, closeErr }
					}
					return value, ok, nil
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
	if context == nil {
		context = NewEvaluationContext()
	}
	iterator, err := NewListIterator(source, context)
	if err != nil {
		return Value{}, fmt.Errorf("List.FirstN: %w", err)
	}
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var predicateCompleted bool
	var predicateKeep bool
	var stopped bool
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if stopped {
			return Value{}, false, nil
		}
		if !hasPending {
			item, ok, nextErr := iterator.NextWithContext(callContext)
			if nextErr != nil {
				wrapped := fmt.Errorf("List.FirstN item %d: %w", sourceIndex, nextErr)
				if isTransientEvaluationError(nextErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.FirstN")
			}
			if !ok {
				stopped = true
				if closeErr := finishListStreamIterator(&iterator, nil, "List.FirstN"); closeErr != nil {
					return Value{}, false, closeErr
				}
				return Value{}, false, nil
			}
			pending, hasPending = item, true
		}
		if !predicateCompleted {
			result, callErr := invokeHostFunctionWithBudgetedArg(predicate, pending, callContext, "List.FirstN predicate")
			if callErr != nil {
				wrapped := fmt.Errorf("List.FirstN predicate item %d: %w", sourceIndex, callErr)
				if isTransientEvaluationError(callErr) {
					return Value{}, false, wrapped
				}
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.FirstN")
			}
			keep, valid := result.Logical()
			if !valid {
				wrapped := fmt.Errorf("%w: List.FirstN condition must return logical", ErrTypeMismatch)
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, "List.FirstN")
			}
			predicateKeep, predicateCompleted = keep, true
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		item := pending
		pending, hasPending = Value{}, false
		keep := predicateKeep
		predicateCompleted, predicateKeep = false, false
		if !keep {
			stopped = true
			if closeErr := finishListStreamIterator(&iterator, nil, "List.FirstN"); closeErr != nil {
				return Value{}, false, closeErr
			}
			return Value{}, false, nil
		}
		sourceIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listLastNCondition scans backward and returns the trailing run for which
// the condition remains true. A dynamic source must be completed to determine
// its final item; known-length sources only force the tested suffix.
func listLastNCondition(source, predicate Value, context *EvaluationContext) (Value, error) {
	if source.Kind() != KindList {
		return Value{}, fmt.Errorf("List.LastN list: %w", ErrTypeMismatch)
	}
	if predicate.Kind() != KindFunction {
		return Value{}, fmt.Errorf("List.LastN condition: %w", ErrTypeMismatch)
	}
	if context == nil {
		context = NewEvaluationContext()
	}

	// Suffix discovery is deferred until the result is consumed. The pending
	// item and completed predicate result survive transient failures so a
	// retry never repeats a successful callback.
	generator := &listGeneratorData{}
	var length int64
	var scanIndex int64
	var suffixStart int64
	var outputIndex int64
	var lengthKnown bool
	var scanComplete bool
	var pending Value
	var hasPending bool
	var predicateCompleted bool
	var predicateKeep bool
	var terminalErr error

	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}

		if !lengthKnown {
			discoveredLength, err := source.ListLengthWithContext(callContext)
			if err != nil {
				wrapped := fmt.Errorf("List.LastN length: %w", err)
				if isTransientEvaluationError(err) {
					return Value{}, false, wrapped
				}
				terminalErr = wrapped
				return Value{}, false, terminalErr
			}
			length = discoveredLength
			scanIndex = length - 1
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

			suffixStart = length
			lengthKnown = true
		}

		for !scanComplete && scanIndex >= 0 {
			if !hasPending {
				item, err := source.ListItem(callContext, scanIndex)
				if err != nil {
					wrapped := fmt.Errorf("List.LastN item %d: %w", scanIndex, err)
					if isTransientEvaluationError(err) {
						return Value{}, false, wrapped
					}
					terminalErr = wrapped
					return Value{}, false, terminalErr
				}
				pending, hasPending = item, true
			}
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

			if !predicateCompleted {
				result, err := invokeHostFunctionWithBudgetedArg(predicate, pending, callContext, "List.LastN predicate")
				if err != nil {
					wrapped := fmt.Errorf("List.LastN predicate item %d: %w", scanIndex, err)
					if isTransientEvaluationError(err) {
						return Value{}, false, wrapped
					}
					terminalErr = wrapped
					return Value{}, false, terminalErr
				}
				keep, valid := result.Logical()
				if !valid {
					terminalErr = fmt.Errorf("%w: List.LastN condition must return logical", ErrTypeMismatch)
					return Value{}, false, terminalErr
				}
				predicateKeep, predicateCompleted = keep, true
			}
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			if !predicateKeep {
				suffixStart = scanIndex + 1
				scanComplete = true
				pending, hasPending = Value{}, false
				predicateCompleted, predicateKeep = false, false
				break
			}
			suffixStart = scanIndex
			scanIndex--
			pending, hasPending = Value{}, false
			predicateCompleted, predicateKeep = false, false
		}
		if scanIndex < 0 {
			scanComplete = true
		}
		if !scanComplete {
			return Value{}, false, nil
		}
		if outputIndex >= length-suffixStart {
			return Value{}, false, nil
		}
		item, err := source.ListItem(callContext, suffixStart+outputIndex)
		if err != nil {
			wrapped := fmt.Errorf("List.LastN output item %d: %w", suffixStart+outputIndex, err)
			if isTransientEvaluationError(err) {
				return Value{}, false, wrapped
			}
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		outputIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}


// listLastNCountView returns the final count items without eagerly completing
// a dynamic source. Length discovery and output reads are memoized by the
// returned generator, while transient failures leave the operation retryable.
func listLastNCountView(source Value, count int64, context *EvaluationContext) Value {
	if count == 0 {
		return ListValue()
	}
	if length, known := source.ListLength(); known {
		if count > length {
			count = length
		}
		return listSliceView(source, length-count, count)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	generator := &listGeneratorData{}
	var length int64
	var outputStart int64
	var outputCount int64
	var outputIndex int64
	var lengthKnown bool
	var terminalErr error
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !lengthKnown {
			discoveredLength, err := source.ListLengthWithContext(callContext)
			if err != nil {
				wrapped := fmt.Errorf("List.LastN length: %w", err)
				if isTransientEvaluationError(err) {
					return Value{}, false, wrapped
				}
				terminalErr = wrapped
				return Value{}, false, terminalErr
			}
			length = discoveredLength
			outputCount = count
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

			if outputCount > length {
				outputCount = length
			}
			outputStart = length - outputCount
			lengthKnown = true
		}
		if outputIndex >= outputCount {
			return Value{}, false, nil
		}
		itemIndex := outputStart + outputIndex
		item, err := source.ListItem(callContext, itemIndex)
		if err != nil {
			wrapped := fmt.Errorf("List.LastN item %d: %w", itemIndex, err)
			if isTransientEvaluationError(err) {
				return Value{}, false, wrapped
			}
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		outputIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}
}

// listSkipCountView returns a lazy suffix after removing a fixed prefix.
func listSkipCountView(source Value, count int64, context *EvaluationContext, functionName string) (Value, error) {
	if count == 0 { return source, nil }
	if source.listGenerator == nil {
		length, known := source.ListLength()
		if !known { return Value{}, fmt.Errorf("%w: %s expects a list", ErrTypeMismatch, functionName) }
		if count > length { count = length }
		return listSliceView(source, count, length-count), nil
	}
	iterator, err := NewListIterator(source, context)
	if err != nil { return Value{}, fmt.Errorf("%s: %w", functionName, err) }
	var skipped int64
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		for skipped < count {
			_, ok, nextErr := iterator.NextWithContext(callContext)
			if nextErr != nil {
				wrapped := fmt.Errorf("%s skip item %d: %w", functionName, skipped, nextErr)
				if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
				return Value{}, false, finishListStreamIterator(&iterator, wrapped, functionName)
			}
			if !ok {
				if closeErr := finishListStreamIterator(&iterator, nil, functionName); closeErr != nil { return Value{}, false, closeErr }
				return Value{}, false, nil
			}
			skipped++
		}
		value, ok, nextErr := iterator.NextWithContext(callContext)
		if nextErr != nil {
			wrapped := fmt.Errorf("%s item %d: %w", functionName, skipped, nextErr)
			if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
			return Value{}, false, finishListStreamIterator(&iterator, wrapped, functionName)
		}
		if !ok {
			if closeErr := finishListStreamIterator(&iterator, nil, functionName); closeErr != nil { return Value{}, false, closeErr }
			return Value{}, false, nil
		}
		return value, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

// listSkipWhileCondition keeps the first predicate-false item pending, then
// streams the remainder unchanged. Successful predicate results survive a
// cancellation boundary so user callbacks are not repeated on retry.
func listSkipCondition(source, predicate Value, context *EvaluationContext, functionName string) (Value, error) {
	if source.Kind() != KindList { return Value{}, fmt.Errorf("%s list: %w", functionName, ErrTypeMismatch) }
	if predicate.Kind() != KindFunction { return Value{}, fmt.Errorf("%s condition: %w", functionName, ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }
	iterator, err := NewListIterator(source, context)
	if err != nil { return Value{}, fmt.Errorf("%s: %w", functionName, err) }
	var sourceIndex int64
	var pending Value
	var hasPending bool
	var predicateCompleted bool
	var predicateKeep bool
	var terminalErr error
	skipping := true
	generator := &listGeneratorData{}
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if terminalErr != nil { return Value{}, false, terminalErr }
		for {
			if !hasPending {
				item, ok, nextErr := iterator.NextWithContext(callContext)
				if nextErr != nil {
					wrapped := fmt.Errorf("%s item %d: %w", functionName, sourceIndex, nextErr)
					if isTransientEvaluationError(nextErr) { return Value{}, false, wrapped }
					terminalErr = finishListStreamIterator(&iterator, wrapped, functionName)
					if terminalErr == nil { terminalErr = wrapped }
					return Value{}, false, terminalErr
				}
				if !ok {
					if closeErr := finishListStreamIterator(&iterator, nil, functionName); closeErr != nil { return Value{}, false, closeErr }
					return Value{}, false, nil
				}
				pending, hasPending = item, true
			}
			if skipping && !predicateCompleted {
				result, callErr := invokeHostFunctionWithBudgetedArg(predicate, pending, callContext, functionName+" predicate")
				if callErr != nil {
					wrapped := fmt.Errorf("%s condition item %d: %w", functionName, sourceIndex, callErr)
					if isTransientEvaluationError(callErr) { return Value{}, false, wrapped }
					terminalErr = finishListStreamIterator(&iterator, wrapped, functionName)
					if terminalErr == nil { terminalErr = wrapped }
					return Value{}, false, terminalErr
				}
				keep, valid := result.Logical()
				if !valid {
					wrapped := fmt.Errorf("%w: %s condition must return logical", ErrTypeMismatch, functionName)
					terminalErr = finishListStreamIterator(&iterator, wrapped, functionName)
					if terminalErr == nil { terminalErr = wrapped }
					return Value{}, false, terminalErr
				}
				predicateKeep, predicateCompleted = keep, true
			}
			if err := callContext.HostContext().Err(); err != nil { return Value{}, false, err }
			if skipping && predicateKeep {
				pending, hasPending = Value{}, false
				predicateCompleted, predicateKeep = false, false
				sourceIndex++
				continue
			}
			if skipping { skipping = false }
			value := pending
			pending, hasPending = Value{}, false
			predicateCompleted, predicateKeep = false, false
			sourceIndex++
			return value, true, nil
		}
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}


// listRemoveLastNCondition removes the trailing run accepted by a predicate.
// Dynamic sources must be completed to locate the end; the returned prefix is
// still a lazy view and does not force its retained elements.
func listRemoveLastNCondition(source, predicate Value, context *EvaluationContext) (Value, error) {
	if source.Kind() != KindList { return Value{}, fmt.Errorf("List.RemoveLastN list: %w", ErrTypeMismatch) }
	if predicate.Kind() != KindFunction { return Value{}, fmt.Errorf("List.RemoveLastN condition: %w", ErrTypeMismatch) }
	if context == nil { context = NewEvaluationContext() }

	// Suffix discovery is demand-driven and retryable. In particular, a
	// predicate that completed just before cancellation must not be invoked
	// again when the consumer retries with a live context.
	generator := &listGeneratorData{}
	lengthKnown := false
	var scanIndex int64
	var prefixLength int64
	var outputIndex int64
	var pending Value
	var hasPending bool
	var predicateCompleted bool
	var predicateKeep bool
	var terminalErr error
	scanComplete := false

	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if terminalErr != nil { return Value{}, false, terminalErr }
		if callContext == nil { callContext = context }
		if callContext == nil { callContext = NewEvaluationContext() }
		if err := callContext.HostContext().Err(); err != nil { return Value{}, false, err }

		if !lengthKnown {
			value, err := source.ListLengthWithContext(callContext)
			if err != nil {
				wrapped := fmt.Errorf("List.RemoveLastN length: %w", err)
				if isTransientEvaluationError(err) { return Value{}, false, wrapped }
				terminalErr = wrapped
				return Value{}, false, terminalErr
			}
			scanIndex, prefixLength = value-1, value
			lengthKnown = true
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

		}

		for !scanComplete && scanIndex >= 0 {
			if !hasPending {
				item, err := source.ListItem(callContext, scanIndex)
				if err != nil {
					wrapped := fmt.Errorf("List.RemoveLastN item %d: %w", scanIndex, err)
					if isTransientEvaluationError(err) { return Value{}, false, wrapped }
					terminalErr = wrapped
					return Value{}, false, terminalErr
				}
				pending, hasPending = item, true
			}
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

			if !predicateCompleted {
				result, err := invokeHostFunctionWithBudgetedArg(predicate, pending, callContext, "List.RemoveLastN predicate")
				if err != nil {
					wrapped := fmt.Errorf("List.RemoveLastN condition item %d: %w", scanIndex, err)
					if isTransientEvaluationError(err) { return Value{}, false, wrapped }
					terminalErr = wrapped
					return Value{}, false, terminalErr
				}
				keep, ok := result.Logical()
				if !ok { terminalErr = fmt.Errorf("%w: List.RemoveLastN condition must return logical", ErrTypeMismatch); return Value{}, false, terminalErr }
				predicateKeep, predicateCompleted = keep, true
			}
			if err := callContext.HostContext().Err(); err != nil { return Value{}, false, err }
			if !predicateKeep {
				scanComplete = true
				pending, hasPending = Value{}, false
				predicateCompleted, predicateKeep = false, false
				break
			}
			prefixLength = scanIndex
			scanIndex--
			pending, hasPending = Value{}, false
			predicateCompleted, predicateKeep = false, false
		}
		if scanIndex < 0 { scanComplete = true }
		if !scanComplete { return Value{}, false, nil }
		if outputIndex >= prefixLength { return Value{}, false, nil }
		item, err := source.ListItem(callContext, outputIndex)
		if err != nil {
			wrapped := fmt.Errorf("List.RemoveLastN output item %d: %w", outputIndex, err)
			if isTransientEvaluationError(err) { return Value{}, false, wrapped }
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		outputIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}


// listRemoveLastNCountView defers dynamic suffix discovery until the returned
// list is consumed. Known-length lists can use a zero-copy lazy prefix view.
// Dynamic length and item failures follow the same retry/terminal policy as
// List.LastN: transient consumer failures are retryable; permanent source
// failures are memoized by the result generator.
func listRemoveLastNCountView(source Value, count int64, context *EvaluationContext) (Value, error) {
	if count == 0 {
		return source, nil
	}
	if length, known := source.ListLength(); known {
		if count > length {
			count = length
		}
		return listSliceView(source, 0, length-count), nil
	}
	if context == nil {
		context = NewEvaluationContext()
	}
	generator := &listGeneratorData{}
	var lengthKnown bool
	var outputCount int64
	var outputIndex int64
	var terminalErr error
	generator.next = func(callContext *EvaluationContext, _ int64) (Value, bool, error) {
		if terminalErr != nil {
			return Value{}, false, terminalErr
		}
		if callContext == nil {
			callContext = context
		}
		if callContext == nil {
			callContext = NewEvaluationContext()
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if !lengthKnown {
			length, err := source.ListLengthWithContext(callContext)
			if err != nil {
				wrapped := fmt.Errorf("List.RemoveLastN length: %w", err)
				if isTransientEvaluationError(err) {
					return Value{}, false, wrapped
				}
				terminalErr = wrapped
				return Value{}, false, terminalErr
			}
			// Do not publish the discovered boundary after the consumer has
			// canceled. A retry can reuse the source's completed length.
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}
			if count > length {
				count = length
			}
			outputCount = length - count
			lengthKnown = true
			if err := callContext.HostContext().Err(); err != nil {
				return Value{}, false, err
			}

		}
		if outputIndex >= outputCount {
			return Value{}, false, nil
		}
		item, err := source.ListItem(callContext, outputIndex)
		if err != nil {
			wrapped := fmt.Errorf("List.RemoveLastN output item %d: %w", outputIndex, err)
			if isTransientEvaluationError(err) {
				return Value{}, false, wrapped
			}
			terminalErr = wrapped
			return Value{}, false, terminalErr
		}
		// Keep the same output index if cancellation wins after a successful
		// source read; the underlying lazy list memoizes that item.
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		if err := callContext.HostContext().Err(); err != nil {
			return Value{}, false, err
		}
		outputIndex++
		return item, true, nil
	}
	return Value{kind: KindList, listGenerator: generator}, nil
}

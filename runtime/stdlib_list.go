package runtime

import (
	"fmt"
	"math/big"
)


// reserveListOutputBytes accounts for a newly allocated Value backing slice.
// The estimate is intentionally conservative and checked before allocation.
func reserveListOutputBytes(context *EvaluationContext, count int64, function string) error {
	return reserveListOutputBytesScaled(context, count, 1, function)
}

// reserveListOutputBytesScaled reserves a conservative number of Value slots
// without allowing caller-side multipliers or byte conversion to overflow.
func reserveListOutputBytesScaled(context *EvaluationContext, count, scale int64, function string) error {
	if count <= 0 || scale <= 0 { return nil }
	const valueSize int64 = 24
	maxInt64 := int64(^uint64(0) >> 1)
	if count > maxInt64/scale || count*scale > maxInt64/valueSize {
		return fmt.Errorf("%s output size overflow", function)
	}
	if context == nil { context = NewEvaluationContext() }
	if err := context.consumeBytes(count * scale * valueSize); err != nil {
		return fmt.Errorf("%s output allocation: %w", function, err)
	}
	return nil
}

// checkedListOutputCount adds a scaled component using checked int64
// arithmetic. It is used before reserving or allocating nested list outputs.
func checkedListOutputCount(base, count, scale int64, function string) (int64, error) {
	maxInt64 := int64(^uint64(0) >> 1)
	if base < 0 || count < 0 || scale < 0 || (scale != 0 && count > maxInt64/scale) {
		return 0, fmt.Errorf("%s output size overflow", function)
	}
	extra := count * scale
	if base > maxInt64-extra { return 0, fmt.Errorf("%s output size overflow", function) }
	return base + extra, nil
}

// standardListFunctions returns additional list intrinsics whose semantics
// are implemented in terms of the runtime's structural equality and exact
// rational number model.
func standardListFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunctionWithOptional("List.Contains", []string{"list", "value", "equationCriteria"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria := NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			return listContainsSingleValue(a[0], a[1], criteria, ctx)
		}),
		stdlibFunctionWithOptional("List.ContainsAll", []string{"list", "values", "equationCriteria"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria := NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			return listContainsValuesValue(a[0], a[1], criteria, ctx, true)
		}),
		stdlibFunctionWithOptional("List.ContainsAny", []string{"list", "values", "equationCriteria"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria := NullValue()
			if len(a) > 2 {
				criteria = a[2]
			}
			return listContainsValuesValue(a[0], a[1], criteria, ctx, false)
		}),
		stdlibFunctionWithOptional("List.PositionOf", []string{"list", "value", "occurrence", "equationCriteria"}, []int{2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			occurrence := NullValue()
			criteria := NullValue()
			if len(a) > 2 { occurrence = a[2] }
			if len(a) > 3 { criteria = a[3] }
			return listPositionOfValue(a[0], a[1], occurrence, criteria, ctx)
		}),
		stdlibFunctionWithOptional("List.PositionOfAny", []string{"list", "values", "occurrence", "equationCriteria"}, []int{2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			occurrence := NullValue()
			criteria := NullValue()
			if len(a) > 2 { occurrence = a[2] }
			if len(a) > 3 { criteria = a[3] }
			return listPositionOfAnyValue(a[0], a[1], occurrence, criteria, ctx)
		}),
		stdlibFunction("List.Distinct", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listDistinctValue(a[0], ctx)
		}),
		stdlibFunctionWithOptional("List.Sort", []string{"list", "comparisonCriteria"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria := NullValue()
			if len(a) > 1 { criteria = a[1] }
			return listSortValue(a[0], criteria, ctx)
		}),
		stdlibFunction("List.RemoveNulls", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listRemoveNullsValue(a[0], ctx)
		}),
		stdlibFunction("List.Sum", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listNumericAggregate(a[0], ctx, "List.Sum", false)
		}),
		stdlibFunction("List.Average", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listNumericAggregate(a[0], ctx, "List.Average", true)
		}),
		stdlibFunctionWithOptional("List.Range", []string{"list", "offset", "count"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			count := NullValue()
			if len(a) > 2 {
				count = a[2]
			}
			return listRangeValue(a[0], a[1], count, len(a) > 2, ctx)
		}),

		stdlibFunction("List.InsertRange", []string{"list", "index", "values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.InsertRange list: %w", ErrTypeMismatch) }
			if a[2].Kind() != KindList { return Value{}, fmt.Errorf("List.InsertRange values: %w", ErrTypeMismatch) }
			index, err := listCountArgument(a[1], "List.InsertRange index")
			if err != nil { return Value{}, err }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			if index > int64(len(items)) { return Value{}, fmt.Errorf("List.InsertRange: index %d exceeds list length %d", index, len(items)) }
			values, err := a[2].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			outputCount, err := checkedListOutputCount(int64(len(items)), int64(len(values)), 1, "List.InsertRange")
			if err != nil { return Value{}, err }
			if outputCount > int64(int(^uint(0)>>1)) { return Value{}, fmt.Errorf("List.InsertRange output size exceeds platform limit") }
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.InsertRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, values...)
			out = append(out, items[int(index):]...)
			return Value{kind: KindList, list: out}, nil
		}),
		stdlibFunction("List.RemoveRange", []string{"list", "index", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.RemoveRange list: %w", ErrTypeMismatch) }
			index, err := listCountArgument(a[1], "List.RemoveRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.RemoveRange count")
			if err != nil { return Value{}, err }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.RemoveRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			outputCount := int64(len(items)) - count
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.RemoveRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, len(items)-int(count))
			out = append(out, items[:int(index)]...)
			out = append(out, items[int(index+count):]...)
			return Value{kind: KindList, list: out}, nil
		}),
		stdlibFunction("List.ReplaceRange", []string{"list", "index", "count", "replacement"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.ReplaceRange list: %w", ErrTypeMismatch) }
			if a[3].Kind() != KindList { return Value{}, fmt.Errorf("List.ReplaceRange replacement: %w", ErrTypeMismatch) }
			index, err := listCountArgument(a[1], "List.ReplaceRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.ReplaceRange count")
			if err != nil { return Value{}, err }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.ReplaceRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			replacement, err := a[3].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			outputCount, err := checkedListOutputCount(int64(len(items))-count, int64(len(replacement)), 1, "List.ReplaceRange")
			if err != nil { return Value{}, err }
			if outputCount > int64(int(^uint(0)>>1)) { return Value{}, fmt.Errorf("List.ReplaceRange output size exceeds platform limit") }
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.ReplaceRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, replacement...)
			out = append(out, items[int(index+count):]...)
			return Value{kind: KindList, list: out}, nil
		}),

		stdlibFunction("List.Union", []string{"lists"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listSetOperation(a[0], ctx, "union")
		}),
		stdlibFunction("List.Intersect", []string{"lists"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listSetOperation(a[0], ctx, "intersect")
		}),
		stdlibFunction("List.Difference", []string{"lists"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listSetOperation(a[0], ctx, "difference")
		}),
		stdlibFunction("List.Split", []string{"list", "pageSize"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.Split list: %w", ErrTypeMismatch) }
			pageSize, err := listCountArgument(a[1], "List.Split pageSize")
			if err != nil { return Value{}, err }
			if pageSize == 0 { return Value{}, fmt.Errorf("List.Split pageSize must be greater than zero") }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			if len(items) == 0 { return ListValue(), nil }
			if pageSize > int64(len(items)) { pageSize = int64(len(items)) }
			size := int(pageSize)
			pageCount := 1 + (len(items)-1)/size
			// Split owns each page buffer and the outer page buffer. Transfer those
			// buffers directly instead of routing them through defensive-copy constructors.
			reservationCount, err := checkedListOutputCount(int64(len(items)), int64(pageCount), 1, "List.Split")
			if err != nil { return Value{}, err }
			if err := reserveListOutputBytes(ctx, reservationCount, "List.Split"); err != nil { return Value{}, err }
			pages := make([]Value, 0, pageCount)
			for start := 0; start < len(items); {
				end := len(items)
				if size < len(items)-start { end = start + size }
				page := make([]Value, end-start)
				copy(page, items[start:end])
				pages = append(pages, Value{kind: KindList, list: page})
				start = end
			}
			return Value{kind: KindList, list: pages}, nil
		}),
	}
}

func listSetOperation(listsValue Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	// Union can always use the iterator-backed implementation. Materializing
	// an ordinary outer list here would force its element thunks before the
	// caller requests any output, violating the list's demand-driven contract.
	if operation == "union" {
		return listUnionValue(listsValue, context)
	}

	if operation == "intersect" || operation == "difference" {
		return listSetFilterListsValue(listsValue, context, operation)
	}
	return Value{}, fmt.Errorf("List.%s: unsupported set operation", operation)
}

func listCountArgument(value Value, name string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%w: %s requires an integer", ErrTypeMismatch, name)
	}
	count := number.Num().Int64()
	if count < 0 { return 0, fmt.Errorf("%w: %s requires a non-negative integer", ErrTypeMismatch, name) }
	return count, nil
}

// listFindFirst performs a demand-driven search. In particular, it does not
// force elements after the first match and can terminate over an unbounded
// generated list.
func listFindFirst(list, target Value, context *EvaluationContext, functionName string) (int64, bool, error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return 0, false, fmt.Errorf("%s: %w", functionName, err)
	}
	defer iterator.Close()
	var index int64
	for {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return 0, false, fmt.Errorf("%s item %d: %w", functionName, index, nextErr)
		}
		if !ok {
			return 0, false, nil
		}
		equal, compareErr := valuesEqualWithContext(item, target, context)
		if compareErr != nil {
			return 0, false, fmt.Errorf("%s item %d: %w", functionName, index, compareErr)
		}
		if equal {
			return index, true, nil
		}
		index++
	}
}


// listNumericAggregate folds a list incrementally so finite generated lists do
// not need to be materialized before aggregation. Null values are ignored.
func listNumericAggregate(list Value, context *EvaluationContext, functionName string, average bool) (Value, error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", functionName, err)
	}
	defer iterator.Close()
	sum := new(big.Rat)
	var count int64
	for index := int64(0); ; index++ {
		item, ok, nextErr := iterator.NextWithContext(context)
		if nextErr != nil {
			return Value{}, fmt.Errorf("%s item %d: %w", functionName, index, nextErr)
		}
		if !ok {
			break
		}
		if item.Kind() == KindNull {
			continue
		}
		number, ok := item.Number()
		if !ok {
			return Value{}, fmt.Errorf("%w: %s item %d is not a number or null", ErrTypeMismatch, functionName, index)
		}
		sum.Add(sum, number)
		count++
	}
	if average {
		if count == 0 {
			return NullValue(), nil
		}
		sum.Quo(sum, new(big.Rat).SetInt64(count))
	}
	return NumberValue(sum), nil
}

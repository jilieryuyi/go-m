package runtime

import (
	"fmt"
	"math/big"
	"unsafe"
)

// reserveListOutputBytes accounts for a newly allocated Value backing slice.
// The estimate is intentionally conservative and checked before allocation.
func reserveListOutputBytes(context *EvaluationContext, count int64, function string) error {
	return reserveListOutputBytesScaled(context, count, 1, function)
}

// reserveListOutputBytesScaled reserves a conservative number of Value slots
// without allowing caller-side multipliers or byte conversion to overflow.
func reserveListOutputBytesScaled(context *EvaluationContext, count, scale int64, function string) error {
	if count <= 0 || scale <= 0 {
		return nil
	}
	const valueSize int64 = 24
	maxInt64 := int64(^uint64(0) >> 1)
	if count > maxInt64/scale || count*scale > maxInt64/valueSize {
		return fmt.Errorf("%s output size overflow", function)
	}
	if context == nil {
		context = NewEvaluationContext()
	}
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
	if base > maxInt64-extra {
		return 0, fmt.Errorf("%s output size overflow", function)
	}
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
			if len(a) > 2 {
				occurrence = a[2]
			}
			if len(a) > 3 {
				criteria = a[3]
			}
			return listPositionOfValue(a[0], a[1], occurrence, criteria, ctx)
		}),
		stdlibFunctionWithOptional("List.PositionOfAny", []string{"list", "values", "occurrence", "equationCriteria"}, []int{2, 3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			occurrence := NullValue()
			criteria := NullValue()
			if len(a) > 2 {
				occurrence = a[2]
			}
			if len(a) > 3 {
				criteria = a[3]
			}
			return listPositionOfAnyValue(a[0], a[1], occurrence, criteria, ctx)
		}),
		stdlibFunction("List.Distinct", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listDistinctValue(a[0], ctx)
		}),
		stdlibFunctionWithOptional("List.Sort", []string{"list", "comparisonCriteria"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			criteria := NullValue()
			if len(a) > 1 {
				criteria = a[1]
			}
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
			if a[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.InsertRange list: %w", ErrTypeMismatch)
			}
			if a[2].Kind() != KindList {
				return Value{}, fmt.Errorf("List.InsertRange values: %w", ErrTypeMismatch)
			}
			index, err := listCountArgument(a[1], "List.InsertRange index")
			if err != nil {
				return Value{}, err
			}
			items, err := listItemsForOwnedOutput(a[0], ctx)
			if err != nil {
				return Value{}, err
			}
			if index > int64(len(items)) {
				return Value{}, fmt.Errorf("List.InsertRange: index %d exceeds list length %d", index, len(items))
			}
			values, err := listItemsForOwnedOutput(a[2], ctx)
			if err != nil {
				return Value{}, err
			}
			outputCount, err := checkedListOutputCount(int64(len(items)), int64(len(values)), 1, "List.InsertRange")
			if err != nil {
				return Value{}, err
			}
			if outputCount > int64(int(^uint(0)>>1)) {
				return Value{}, fmt.Errorf("List.InsertRange output size exceeds platform limit")
			}
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.InsertRange"); err != nil {
				return Value{}, err
			}
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, values...)
			out = append(out, items[int(index):]...)
			return listValueOwned(out), nil
		}),
		stdlibFunction("List.RemoveRange", []string{"list", "index", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.RemoveRange list: %w", ErrTypeMismatch)
			}
			index, err := listCountArgument(a[1], "List.RemoveRange index")
			if err != nil {
				return Value{}, err
			}
			count, err := listCountArgument(a[2], "List.RemoveRange count")
			if err != nil {
				return Value{}, err
			}
			items, err := listItemsForOwnedOutput(a[0], ctx)
			if err != nil {
				return Value{}, err
			}
			if index > int64(len(items)) || count > int64(len(items))-index {
				return Value{}, fmt.Errorf("List.RemoveRange: range [%d, %d) exceeds list length %d", index, index+count, len(items))
			}
			outputCount := int64(len(items)) - count
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.RemoveRange"); err != nil {
				return Value{}, err
			}
			out := make([]Value, 0, len(items)-int(count))
			out = append(out, items[:int(index)]...)
			out = append(out, items[int(index+count):]...)
			return listValueOwned(out), nil
		}),
		stdlibFunction("List.ReplaceRange", []string{"list", "index", "count", "replacement"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.ReplaceRange list: %w", ErrTypeMismatch)
			}
			if a[3].Kind() != KindList {
				return Value{}, fmt.Errorf("List.ReplaceRange replacement: %w", ErrTypeMismatch)
			}
			index, err := listCountArgument(a[1], "List.ReplaceRange index")
			if err != nil {
				return Value{}, err
			}
			count, err := listCountArgument(a[2], "List.ReplaceRange count")
			if err != nil {
				return Value{}, err
			}
			items, err := listItemsForOwnedOutput(a[0], ctx)
			if err != nil {
				return Value{}, err
			}
			if index > int64(len(items)) || count > int64(len(items))-index {
				return Value{}, fmt.Errorf("List.ReplaceRange: range [%d, %d) exceeds list length %d", index, index+count, len(items))
			}
			replacement, err := listItemsForOwnedOutput(a[3], ctx)
			if err != nil {
				return Value{}, err
			}
			outputCount, err := checkedListOutputCount(int64(len(items))-count, int64(len(replacement)), 1, "List.ReplaceRange")
			if err != nil {
				return Value{}, err
			}
			if outputCount > int64(int(^uint(0)>>1)) {
				return Value{}, fmt.Errorf("List.ReplaceRange output size exceeds platform limit")
			}
			if err := reserveListOutputBytesScaled(ctx, outputCount, 1, "List.ReplaceRange"); err != nil {
				return Value{}, err
			}
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, replacement...)
			out = append(out, items[int(index+count):]...)
			return listValueOwned(out), nil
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
			if a[0].Kind() != KindList {
				return Value{}, fmt.Errorf("List.Split list: %w", ErrTypeMismatch)
			}
			pageSize, err := listCountArgument(a[1], "List.Split pageSize")
			if err != nil {
				return Value{}, err
			}
			if pageSize == 0 {
				return Value{}, fmt.Errorf("List.Split pageSize must be greater than zero")
			}
			items, err := listItemsForOwnedOutput(a[0], ctx)
			if err != nil {
				return Value{}, err
			}
			if len(items) == 0 {
				return ListValue(), nil
			}
			if pageSize > int64(len(items)) {
				pageSize = int64(len(items))
			}
			size := int(pageSize)
			pageCount := 1 + (len(items)-1)/size
			// Split owns each page buffer and the outer page buffer. Transfer those
			// buffers directly instead of routing them through defensive-copy constructors.
			reservationCount, err := checkedListOutputCount(int64(len(items)), int64(pageCount), 1, "List.Split")
			if err != nil {
				return Value{}, err
			}
			const splitValueSize int64 = int64(unsafe.Sizeof(Value{}))
			maxInt64 := int64(^uint64(0) >> 1)
			if reservationCount > maxInt64/splitValueSize {
				return Value{}, fmt.Errorf("List.Split output size overflow")
			}
			if err := ctx.consumeBytes(reservationCount * splitValueSize); err != nil {
				return Value{}, fmt.Errorf("List.Split output allocation: %w", err)
			}
			pages := make([]Value, 0, pageCount)
			for start := 0; start < len(items); {
				end := len(items)
				if size < len(items)-start {
					end = start + size
				}
				page := make([]Value, end-start)
				copy(page, items[start:end])
				pages = append(pages, listValueOwned(page))
				start = end
			}
			return listValueOwned(pages), nil
		}),
	}
}

// validateKnownListSetInputs rejects malformed inner lists before returning a
// lazy set-operation result. Dynamic outer lists remain demand-driven and are
// validated as each input is consumed by the streaming implementation.
func validateKnownListSetInputs(listsValue Value, context *EvaluationContext, operation string) error {
	if context == nil {
		context = NewEvaluationContext()
	}
	if listsValue.isEagerList() {
		for index, list := range listsValue.list {
			if list.Kind() != KindList {
				return fmt.Errorf("List.%s input %d: %w", operation, index, ErrTypeMismatch)
			}
		}
		return nil
	}
	// M list literals are represented as lazy thunks, even when their outer
	// shape is statically finite. Force only those outer items so malformed
	// set-operation arguments fail at invocation time. An inner list literal
	// is returned as a lazyList value; its elements are not forced here.
	if listsValue.kind == KindList && listsValue.lazyList != nil {
		for index, thunk := range listsValue.lazyList {
			list, err := thunk.Force(context)
			if err != nil {
				return fmt.Errorf("List.%s input %d: %w", operation, index, err)
			}
			if list.Kind() != KindList {
				return fmt.Errorf("List.%s input %d: %w", operation, index, ErrTypeMismatch)
			}
		}
	}
	return nil
}

func listSetOperation(listsValue Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if operation != "union" && operation != "intersect" && operation != "difference" {
		return Value{}, fmt.Errorf("List.%s: unsupported set operation", operation)
	}
	if err := validateKnownListSetInputs(listsValue, context, operation); err != nil {
		return Value{}, err
	}
	if listsValue.isEagerList() && listsValue.allItemsEagerLists() {
		return listSetOperationEager(listsValue, context, operation)
	}
	// Union and set filters stream their inputs so ordinary lazy lists and
	// generated lists are never forced before the caller requests output.
	if operation == "union" {
		return listUnionValue(listsValue, context)
	}
	return listSetFilterListsValue(listsValue, context, operation)
}

func (v Value) isEagerList() bool {
	return v.kind == KindList && v.listGenerator == nil && v.lazyList == nil &&
		v.listRange == nil && v.listView == nil && v.listConcat == nil && v.listZip == nil
}

func (v Value) allItemsEagerLists() bool {
	for _, item := range v.list {
		if !item.isEagerList() {
			return false
		}
	}
	return true
}

// listSetOperationEager implements set operations for inputs whose lists and
// items are already materialized. It charges retained membership indexes,
// output duplicate indexes, and published output slices without charging an
// extra materialization of the eager inputs.
func listSetOperationEager(listsValue Value, context *EvaluationContext, operation string) (Value, error) {
	materialized := make([][]Value, 0, len(listsValue.list))
	for _, list := range listsValue.list {
		materialized = append(materialized, list.list)
	}
	if len(materialized) == 0 {
		return ListValue(), nil
	}

	membership := make([]listValueSet, len(materialized))
	if operation == "intersect" || operation == "difference" {
		for listIndex := 1; listIndex < len(materialized); listIndex++ {
			for itemIndex, candidate := range materialized[listIndex] {
				if err := membership[listIndex].addWithContext(candidate, context,
					fmt.Sprintf("List.%s input %d item %d", operation, listIndex, itemIndex)); err != nil {
					return Value{}, err
				}
			}
		}
	}

	out := make([]Value, 0)
	outSet := &listValueSet{}
	appendUnique := func(item Value, operationName string) error {
		cursor := 0
		found, compareErr := outSet.contains(item, context, &cursor)
		if compareErr != nil {
			return fmt.Errorf("%s duplicate comparison: %w", operationName, compareErr)
		}
		if found {
			return nil
		}
		snapshot, snapshotErr := snapshotDistinctValue(item, context)
		if snapshotErr != nil {
			return fmt.Errorf("%s snapshot: %w", operationName, snapshotErr)
		}
		if err := reserveListOutputBytesScaled(context, 1, 2, operationName); err != nil {
			return err
		}
		if err := outSet.addWithContext(snapshot, context, operationName); err != nil {
			return err
		}
		out = append(out, snapshot)
		return nil
	}

	for itemIndex, item := range materialized[0] {
		include := true
		for listIndex := 1; listIndex < len(materialized); listIndex++ {
			cursor := 0
			found, membershipErr := membership[listIndex].contains(item, context, &cursor)
			if membershipErr != nil {
				return Value{}, fmt.Errorf("List.%s input %d item comparison %d: %w", operation, listIndex, cursor, membershipErr)
			}
			switch operation {
			case "union":
				// Union accumulates every input in stable input order.
			case "intersect":
				include = include && found
			case "difference":
				include = include && !found
			}
		}
		if include {
			if err := appendUnique(item, fmt.Sprintf("List.%s first input item %d", operation, itemIndex)); err != nil {
				return Value{}, err
			}
		}
	}
	if operation == "union" {
		for listIndex := 1; listIndex < len(materialized); listIndex++ {
			for itemIndex, item := range materialized[listIndex] {
				if err := appendUnique(item, fmt.Sprintf("List.Union input %d item %d", listIndex, itemIndex)); err != nil {
					return Value{}, err
				}
			}
		}
	}
	return ListValue(out...), nil
}

// listItemsForOwnedOutput reads list items for an operation that reserves the
// replacement output buffer separately. It intentionally does not charge a
// second backing array for already-eager list inputs.
func listItemsForOwnedOutput(list Value, context *EvaluationContext) ([]Value, error) {
	if list.listGenerator == nil {
		length, ok := list.ListLength()
		if !ok {
			return nil, ErrTypeMismatch
		}
		if length == 0 {
			return nil, nil
		}
		if length > int64(int(^uint(0)>>1)) {
			return nil, ErrListTooLarge
		}
		items := make([]Value, 0, int(length))
		for index := int64(0); index < length; index++ {
			item, err := list.listItemWithContextMode(context, index, true)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	}
	return list.ListWithContext(context)
}

func listCountArgument(value Value, name string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%w: %s requires an integer", ErrTypeMismatch, name)
	}
	count := number.Num().Int64()
	if count < 0 {
		return 0, fmt.Errorf("%w: %s requires a non-negative integer", ErrTypeMismatch, name)
	}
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

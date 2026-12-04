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
		stdlibFunction("List.Contains", []string{"list", "value"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			_, found, err := listFindFirst(a[0], a[1], ctx, "List.Contains")
			if err != nil { return Value{}, err }
			return LogicalValue(found), nil
		}),
		stdlibFunction("List.PositionOf", []string{"list", "value"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			index, found, err := listFindFirst(a[0], a[1], ctx, "List.PositionOf")
			if err != nil { return Value{}, err }
			if !found { return NumberFromInt64(-1), nil }
			return NumberFromInt64(index), nil
		}),
		stdlibFunction("List.Distinct", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			return listDistinctValue(a[0], ctx)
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

		stdlibFunction("List.InsertRange", []string{"list", "index", "values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.InsertRange list: %w", ErrTypeMismatch) }
			if a[2].Kind() != KindList { return Value{}, fmt.Errorf("List.InsertRange values: %w", ErrTypeMismatch) }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.InsertRange index")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) { return Value{}, fmt.Errorf("List.InsertRange: index %d exceeds list length %d", index, len(items)) }
			values, err := a[2].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			outputCount, err := checkedListOutputCount(int64(len(items)), int64(len(values)), 1, "List.InsertRange")
			if err != nil { return Value{}, err }
			if outputCount > int64(int(^uint(0)>>1)) { return Value{}, fmt.Errorf("List.InsertRange output size exceeds platform limit") }
			if err := reserveListOutputBytesScaled(ctx, outputCount, 2, "List.InsertRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, values...)
			out = append(out, items[int(index):]...)
			return ListValue(out...), nil
		}),
		stdlibFunction("List.RemoveRange", []string{"list", "index", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.RemoveRange list: %w", ErrTypeMismatch) }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.RemoveRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.RemoveRange count")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.RemoveRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			outputCount := int64(len(items)) - count
			if err := reserveListOutputBytesScaled(ctx, outputCount, 2, "List.RemoveRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, len(items)-int(count))
			out = append(out, items[:int(index)]...)
			out = append(out, items[int(index+count):]...)
			return ListValue(out...), nil
		}),
		stdlibFunction("List.ReplaceRange", []string{"list", "index", "count", "replacement"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			if a[0].Kind() != KindList { return Value{}, fmt.Errorf("List.ReplaceRange list: %w", ErrTypeMismatch) }
			if a[3].Kind() != KindList { return Value{}, fmt.Errorf("List.ReplaceRange replacement: %w", ErrTypeMismatch) }
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.ReplaceRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.ReplaceRange count")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.ReplaceRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			replacement, err := a[3].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			outputCount, err := checkedListOutputCount(int64(len(items))-count, int64(len(replacement)), 1, "List.ReplaceRange")
			if err != nil { return Value{}, err }
			if outputCount > int64(int(^uint(0)>>1)) { return Value{}, fmt.Errorf("List.ReplaceRange output size exceeds platform limit") }
			if err := reserveListOutputBytesScaled(ctx, outputCount, 2, "List.ReplaceRange"); err != nil { return Value{}, err }
			out := make([]Value, 0, int(outputCount))
			out = append(out, items[:int(index)]...)
			out = append(out, replacement...)
			out = append(out, items[int(index+count):]...)
			return ListValue(out...), nil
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
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			pageSize, err := listCountArgument(a[1], "List.Split pageSize")
			if err != nil { return Value{}, err }
			if pageSize == 0 { return Value{}, fmt.Errorf("List.Split pageSize must be greater than zero") }
			if len(items) == 0 { return ListValue(), nil }
			if pageSize > int64(len(items)) { pageSize = int64(len(items)) }
			size := int(pageSize)
			pageCount := 1 + (len(items)-1)/size
			// Split copies every item into a page and allocates an outer page slice.
			reservationCount, err := checkedListOutputCount(int64(len(items)), int64(pageCount), 2, "List.Split")
			if err != nil { return Value{}, err }
			if err := reserveListOutputBytes(ctx, reservationCount, "List.Split"); err != nil { return Value{}, err }
			pages := make([]Value, 0, pageCount)
			for start := 0; start < len(items); {
				end := len(items)
				if size < len(items)-start { end = start + size }
				pages = append(pages, ListValue(items[start:end]...))
				start = end
			}
			return ListValue(pages...), nil
		}),
	}
}

func listSetOperation(listsValue Value, context *EvaluationContext, operation string) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	if operation == "union" {
		if listsValue.listGenerator != nil {
			return listUnionValue(listsValue, context)
		}
		outer, outerErr := listsValue.ListWithContext(context)
		if outerErr != nil {
			return Value{}, outerErr
		}
		for _, candidate := range outer {
			if candidate.Kind() == KindList && candidate.listGenerator != nil {
				return listUnionValue(listsValue, context)
			}
		}
	}

	lists, err := listsValue.ListWithContext(context)
	if err != nil {
		return Value{}, err
	}
	if operation != "union" && len(lists) > 0 && lists[0].Kind() == KindList && lists[0].listGenerator != nil {
		return listSetFilterValue(lists[0], lists[1:], context, operation)
	}

	materialized := make([][]Value, len(lists))
	for i, list := range lists {
		materialized[i], err = list.ListWithContext(context)
		if err != nil {
			return Value{}, fmt.Errorf("List.%s input %d: %w", operation, i, err)
		}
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
			default:
				return Value{}, fmt.Errorf("List.%s: unsupported set operation", operation)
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

func listCountArgument(value Value, name string) (int64, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || !number.Num().IsInt64() {
		return 0, fmt.Errorf("%w: %s requires an integer", ErrTypeMismatch, name)
	}
	count := number.Num().Int64()
	if count < 0 { return 0, fmt.Errorf("%s requires a non-negative integer", name) }
	return count, nil
}

const maxDistinctSnapshotDepth = 256

func snapshotDistinctValue(value Value, context *EvaluationContext) (Value, error) {
	if context == nil {
		context = NewEvaluationContext()
	}
	return snapshotDistinctValueAtDepth(value, context, 0)
}

func snapshotDistinctValueAtDepth(value Value, context *EvaluationContext, depth int) (Value, error) {
	if depth > maxDistinctSnapshotDepth {
		return Value{}, fmt.Errorf("List snapshot exceeds maximum nesting depth %d", maxDistinctSnapshotDepth)
	}
	switch value.Kind() {
	case KindList:
		iterator, err := NewListIterator(value, context)
		if err != nil {
			return Value{}, err
		}
		snapshot := make([]Value, 0)
		for index := int64(0); ; index++ {
			item, ok, nextErr := iterator.NextWithContext(context)
			if nextErr != nil {
				return Value{}, fmt.Errorf("list item %d: %w", index, nextErr)
			}
			if !ok {
				break
			}
			// ListValue copies the supplied slice, so account for both the
			// incremental builder slot and the immutable value's backing slot.
			if err := reserveListOutputBytesScaled(context, 1, 2, "List snapshot"); err != nil {
				return Value{}, fmt.Errorf("list item %d: %w", index, err)
			}
			copied, copyErr := snapshotDistinctValueAtDepth(item, context, depth+1)
			if copyErr != nil {
				return Value{}, fmt.Errorf("list item %d: %w", index, copyErr)
			}
			snapshot = append(snapshot, copied)
		}
		return ListValue(snapshot...), nil
	case KindRecord:
		fields := value.record
		lazyFields := value.lazyFields
		if value.embeddedDocument != nil {
			backing, ok := value.recordBackingValue()
			if !ok {
				return Value{}, ErrInvalidEmbeddedDocument
			}
			fields = backing.record
			lazyFields = backing.lazyFields
		}
		if lazyFields != nil {
			snapshot := make([]RecordField, 0, len(lazyFields))
			for index, field := range lazyFields {
				if err := reserveListOutputBytesScaled(context, 1, 2, "Record snapshot"); err != nil {
					return Value{}, fmt.Errorf("record field %q: %w", field.Name, err)
				}
				// RecordField includes a string header and a Value. Charge a
				// conservative fixed overhead plus the retained field name.
				if err := context.consumeBytes(int64(24 + len(field.Name))); err != nil {
					return Value{}, fmt.Errorf("record field %q allocation: %w", field.Name, err)
				}
				fieldValue, forceErr := field.Thunk.Force(context)
				if forceErr != nil {
					return Value{}, fmt.Errorf("record field %q: %w", field.Name, forceErr)
				}
				copied, copyErr := snapshotDistinctValueAtDepth(fieldValue, context, depth+1)
				if copyErr != nil {
					return Value{}, fmt.Errorf("record field %q: %w", field.Name, copyErr)
				}
				snapshot = append(snapshot, RecordField{Name: field.Name, Value: copied})
				_ = index
			}
			return RecordValue(snapshot...)
		}
		snapshot := make([]RecordField, 0, len(fields))
		for index, field := range fields {
			if err := reserveListOutputBytesScaled(context, 1, 2, "Record snapshot"); err != nil {
				return Value{}, fmt.Errorf("record field %q: %w", field.Name, err)
			}
			if err := context.consumeBytes(int64(24 + len(field.Name))); err != nil {
				return Value{}, fmt.Errorf("record field %q allocation: %w", field.Name, err)
			}
			copied, copyErr := snapshotDistinctValueAtDepth(field.Value, context, depth+1)
			if copyErr != nil {
				return Value{}, fmt.Errorf("record field %q: %w", field.Name, copyErr)
			}
			snapshot = append(snapshot, RecordField{Name: field.Name, Value: copied})
			_ = index
		}
		return RecordValue(snapshot...)
	default:
		return value, nil
	}
}

 
// listFindFirst performs a demand-driven search. In particular, it does not
// force elements after the first match and can terminate over an unbounded
// generated list.
func listFindFirst(list, target Value, context *EvaluationContext, functionName string) (int64, bool, error) {
	iterator, err := NewListIterator(list, context)
	if err != nil {
		return 0, false, fmt.Errorf("%s: %w", functionName, err)
	}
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

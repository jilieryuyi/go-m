package runtime

import (
	"fmt"
	"math/big"
)

// standardListFunctions returns additional list intrinsics whose semantics
// are implemented in terms of the runtime's structural equality and exact
// rational number model.
func standardListFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.Contains", []string{"list", "value"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			for i, item := range items {
				equal, compareErr := valuesEqualWithContext(item, a[1], ctx)
				if compareErr != nil { return Value{}, fmt.Errorf("List.Contains item %d: %w", i, compareErr) }
				if equal { return LogicalValue(true), nil }
			}
			return LogicalValue(false), nil
		}),
		stdlibFunction("List.PositionOf", []string{"list", "value"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			for i, item := range items {
				equal, compareErr := valuesEqualWithContext(item, a[1], ctx)
				if compareErr != nil { return Value{}, fmt.Errorf("List.PositionOf item %d: %w", i, compareErr) }
				if equal { return NumberFromInt64(int64(i)), nil }
			}
			return NumberFromInt64(-1), nil
		}),
		stdlibFunction("List.Distinct", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			out := make([]Value, 0, len(items))
			for i, item := range items {
				duplicate := false
				for _, existing := range out {
					equal, compareErr := valuesEqualWithContext(item, existing, ctx)
					if compareErr != nil { return Value{}, fmt.Errorf("List.Distinct item %d: %w", i, compareErr) }
					if equal { duplicate = true; break }
				}
				if !duplicate {
					// Keep a stable eager snapshot of composite values retained by
					// the distinct set. Their lazy field thunks may otherwise remain
					// tied to the source expression's evaluation environment.
					snapshot, snapshotErr := snapshotDistinctValue(item, ctx)
					if snapshotErr != nil { return Value{}, fmt.Errorf("List.Distinct item %d: %w", i, snapshotErr) }
					out = append(out, snapshot)
				}
			}
			return ListValue(out...), nil
		}),
		stdlibFunction("List.RemoveNulls", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			out := make([]Value, 0, len(items))
			for _, item := range items { if item.Kind() != KindNull { out = append(out, item) } }
			return ListValue(out...), nil
		}),
		stdlibFunction("List.Sum", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			sum := new(big.Rat)
			for i, item := range items {
				if item.Kind() == KindNull { continue }
				number, ok := item.Number()
				if !ok { return Value{}, fmt.Errorf("%w: List.Sum item %d is not a number or null", ErrTypeMismatch, i) }
				sum.Add(sum, number)
			}
			return NumberValue(sum), nil
		}),
		stdlibFunction("List.Average", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			sum := new(big.Rat)
			count := int64(0)
			for i, item := range items {
				if item.Kind() == KindNull { continue }
				number, ok := item.Number()
				if !ok { return Value{}, fmt.Errorf("%w: List.Average item %d is not a number or null", ErrTypeMismatch, i) }
				sum.Add(sum, number)
				count++
			}
			if count == 0 { return NullValue(), nil }
			return NumberValue(sum.Quo(sum, new(big.Rat).SetInt64(count))), nil
		}),

		stdlibFunction("List.FirstN", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[1], "List.FirstN")
			if err != nil { return Value{}, err }
			if count > int64(len(items)) { count = int64(len(items)) }
			return ListValue(items[:int(count)]...), nil
		}),
		stdlibFunction("List.LastN", []string{"list", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[1], "List.LastN")
			if err != nil { return Value{}, err }
			if count > int64(len(items)) { count = int64(len(items)) }
			return ListValue(items[len(items)-int(count):]...), nil
		}),
		stdlibFunction("List.InsertRange", []string{"list", "index", "values"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.InsertRange index")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) { return Value{}, fmt.Errorf("List.InsertRange: index %d exceeds list length %d", index, len(items)) }
			values, err := a[2].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			out := make([]Value, 0, len(items)+len(values))
			out = append(out, items[:int(index)]...)
			out = append(out, values...)
			out = append(out, items[int(index):]...)
			return ListValue(out...), nil
		}),
		stdlibFunction("List.RemoveRange", []string{"list", "index", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.RemoveRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.RemoveRange count")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.RemoveRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			out := make([]Value, 0, len(items)-int(count))
			out = append(out, items[:int(index)]...)
			out = append(out, items[int(index+count):]...)
			return ListValue(out...), nil
		}),
		stdlibFunction("List.ReplaceRange", []string{"list", "index", "count", "replacement"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			index, err := listCountArgument(a[1], "List.ReplaceRange index")
			if err != nil { return Value{}, err }
			count, err := listCountArgument(a[2], "List.ReplaceRange count")
			if err != nil { return Value{}, err }
			if index > int64(len(items)) || count > int64(len(items))-index { return Value{}, fmt.Errorf("List.ReplaceRange: range [%d, %d) exceeds list length %d", index, index+count, len(items)) }
			replacement, err := a[3].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			out := make([]Value, 0, len(items)-int(count)+len(replacement))
			out = append(out, items[:int(index)]...)
			out = append(out, replacement...)
			out = append(out, items[int(index+count):]...)
			return ListValue(out...), nil
		}),
	}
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

func snapshotDistinctValue(value Value, context *EvaluationContext) (Value, error) {
	switch value.Kind() {
	case KindList:
		items, err := value.ListWithContext(context)
		if err != nil { return Value{}, err }
		snapshot := make([]Value, len(items))
		for i, item := range items {
			snapshot[i], err = snapshotDistinctValue(item, context)
			if err != nil { return Value{}, fmt.Errorf("list item %d: %w", i, err) }
		}
		return ListValue(snapshot...), nil
	case KindRecord:
		fields, err := value.FieldsWithContext(context)
		if err != nil { return Value{}, err }
		snapshot := make([]RecordField, len(fields))
		for i, field := range fields {
			snapshot[i].Name = field.Name
			snapshot[i].Value, err = snapshotDistinctValue(field.Value, context)
			if err != nil { return Value{}, fmt.Errorf("record field %q: %w", field.Name, err) }
		}
		return RecordValue(snapshot...)
	default:
		return value, nil
	}
}

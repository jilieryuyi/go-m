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
				if !duplicate { out = append(out, item) }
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
	}
}

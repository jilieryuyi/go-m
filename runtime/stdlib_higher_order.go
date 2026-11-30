package runtime

import (
	"fmt"
	"strings"
)

const maxGeneratedListItems = 1_000_000

// listHigherOrderFunctions provides bounded eager implementations for M list
// combinators. A hard item budget prevents a non-terminating Generate predicate
// from exhausting the process.
func listHigherOrderFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("List.TransformMany", []string{"list", "collectionTransform", "resultTransform"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
			items, err := a[0].ListWithContext(ctx)
			if err != nil { return Value{}, err }
			out := make([]Value, 0)
			for i, item := range items {
				collection, callErr := invokeMFunction(a[1], []Value{item}, ctx)
				if callErr != nil { return Value{}, fmt.Errorf("List.TransformMany collection item %d: %w", i, callErr) }
				values, listErr := collection.ListWithContext(ctx)
				if listErr != nil { return Value{}, fmt.Errorf("%w: List.TransformMany collection transform at item %d must return a list", ErrTypeMismatch, i) }
				for j, value := range values {
					result, resultErr := invokeMFunction(a[2], []Value{item, value}, ctx)
					if resultErr != nil { return Value{}, fmt.Errorf("List.TransformMany result item %d/%d: %w", i, j, resultErr) }
					out = append(out, result)
				}
			}
			return ListValue(out...), nil
		}),
		stdlibFunctionWithOptional("List.Generate", []string{"initial", "condition", "next", "selector"}, []int{3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			state, err := invokeMFunction(a[0], nil, ctx)
			if err != nil { return Value{}, fmt.Errorf("List.Generate initial: %w", err) }
			out := make([]Value, 0)
			for iteration := 0; ; iteration++ {
				keepValue, conditionErr := invokeMFunction(a[1], []Value{state}, ctx)
				if conditionErr != nil { return Value{}, fmt.Errorf("List.Generate condition at item %d: %w", iteration, conditionErr) }
				keep, ok := keepValue.Logical()
				if !ok { return Value{}, fmt.Errorf("%w: List.Generate condition must return logical", ErrTypeMismatch) }
				if !keep { break }
				if len(out) >= maxGeneratedListItems {
					return Value{}, fmt.Errorf("List.Generate exceeded the %d-item runtime limit", maxGeneratedListItems)
				}
				selected := state
				if len(a) > 3 && a[3].Kind() != KindNull {
					selected, err = invokeMFunction(a[3], []Value{state}, ctx)
					if err != nil { return Value{}, fmt.Errorf("List.Generate selector at item %d: %w", iteration, err) }
				}
				out = append(out, selected)
				state, err = invokeMFunction(a[2], []Value{state}, ctx)
				if err != nil { return Value{}, fmt.Errorf("List.Generate next at item %d: %w", iteration, err) }
			}
			return ListValue(out...), nil
		}),
	}
}


// textRepeatFunction returns the Text.Repeat intrinsic independently from
// List functions so it is registered only in the Text module.
func textRepeatFunction() *NativeFunction {
	return stdlibFunction("Text.Repeat", []string{"text", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
		text, ok := a[0].Text()
		if !ok { return Value{}, ErrTypeMismatch }
		count, err := listCountArgument(a[1], "Text.Repeat count")
		if err != nil { return Value{}, err }
		if count > maxGeneratedListItems { return Value{}, fmt.Errorf("Text.Repeat count exceeds the %d-item runtime limit", maxGeneratedListItems) }
		if text != "" && count > int64(int(^uint(0)>>1))/int64(len(text)) {
			return Value{}, fmt.Errorf("Text.Repeat result is too large")
		}
		return TextValue(strings.Repeat(text, int(count))), nil
	})
}

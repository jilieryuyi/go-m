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
			outer, err := NewListIterator(a[0], ctx)
			if err != nil { return Value{}, err }
			var currentItem Value
			var inner *ListIterator
			var outerIndex int64
			var innerIndex int64
			generator := &listGeneratorData{}
			generator.next = func(callCtx *EvaluationContext, outputIndex int64) (Value, bool, error) {
				for {
					if inner != nil {
						value, ok, nextErr := inner.Next()
						if nextErr != nil { return Value{}, false, fmt.Errorf("List.TransformMany collection item %d: %w", outerIndex-1, nextErr) }
						if ok {
							result, callErr := invokeMFunction(a[2], []Value{currentItem, value}, callCtx)
							if callErr != nil { return Value{}, false, fmt.Errorf("List.TransformMany result item %d/%d: %w", outerIndex-1, innerIndex, callErr) }
							innerIndex++
							return result, true, nil
						}
						inner = nil
					}
					item, ok, nextErr := outer.Next()
					if nextErr != nil { return Value{}, false, nextErr }
					if !ok { return Value{}, false, nil }
					currentItem = item
					collection, callErr := invokeMFunction(a[1], []Value{item}, callCtx)
					if callErr != nil { return Value{}, false, fmt.Errorf("List.TransformMany collection item %d: %w", outerIndex, callErr) }
					inner, callErr = NewListIterator(collection, callCtx)
					if callErr != nil { return Value{}, false, fmt.Errorf("%w: List.TransformMany collection transform at item %d must return a list", ErrTypeMismatch, outerIndex) }
					outerIndex++
					innerIndex = 0
				}
			}
			return Value{kind:KindList, listGenerator:generator}, nil
		}),
		stdlibFunctionWithOptional("List.Generate", []string{"initial", "condition", "next", "selector"}, []int{3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			var state Value
			initialized := false
			advance := false
			generator := &listGeneratorData{}
			generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
				if !initialized {
					var err error
					state, err = invokeMFunction(a[0], nil, callCtx)
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate initial: %w", err) }
					initialized = true
				} else if advance {
					var err error
					state, err = invokeMFunction(a[2], []Value{state}, callCtx)
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate next at item %d: %w", index-1, err) }
					advance = false
				}
				keepValue, err := invokeMFunction(a[1], []Value{state}, callCtx)
				if err != nil { return Value{}, false, fmt.Errorf("List.Generate condition at item %d: %w", index, err) }
				keep, ok := keepValue.Logical()
				if !ok { return Value{}, false, fmt.Errorf("%w: List.Generate condition must return logical", ErrTypeMismatch) }
				if !keep { return Value{}, false, nil }
				if index >= maxGeneratedListItems { return Value{}, false, fmt.Errorf("List.Generate exceeded the %d-item runtime limit", maxGeneratedListItems) }
				selected := state
				if len(a) > 3 && a[3].Kind() != KindNull {
					selected, err = invokeMFunction(a[3], []Value{state}, callCtx)
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate selector at item %d: %w", index, err) }
				}
				advance = true
				return selected, true, nil
			}
			return Value{kind:KindList, listGenerator:generator}, nil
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

package runtime

import (
	"fmt"
	"strings"
)

const maxGeneratedListItems = 1_000_000

// listHigherOrderFunctions provides demand-driven M list combinators.
// A hard item budget prevents an unbounded Generate from exhausting the process.
func listHigherOrderFunctions() []*NativeFunction {
	functions := []*NativeFunction{
		stdlibFunctionWithOptional("List.Generate", []string{"initial", "condition", "next", "selector"}, []int{3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
			var state Value
			initialized := false
			advance := false
			conditionEvaluated := false
			conditionKeepsState := false
			generator := &listGeneratorData{}
			generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
				if !initialized {
					var err error
					state, err = invokeMFunction(a[0], nil, callCtx)
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate initial: %w", err) }
					initialized = true
				} else if advance {
					nextState, err := invokeMFunctionWithBudgetedArg(a[2], state, callCtx, "List.Generate next")
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate next at item %d: %w", index-1, err) }
					state = nextState
					advance = false
				}
				var err error
				if !conditionEvaluated {
					keepValue, err := invokeMFunctionWithBudgetedArg(a[1], state, callCtx, "List.Generate condition")
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate condition at item %d: %w", index, err) }
					keep, ok := keepValue.Logical()
					if !ok { return Value{}, false, fmt.Errorf("%w: List.Generate condition must return logical", ErrTypeMismatch) }
					conditionKeepsState = keep
					conditionEvaluated = true
				}
				if !conditionKeepsState { return Value{}, false, nil }
				if index >= maxGeneratedListItems { return Value{}, false, fmt.Errorf("List.Generate exceeded the %d-item runtime limit", maxGeneratedListItems) }
				selected := state
				if len(a) > 3 && a[3].Kind() != KindNull {
					selected, err = invokeMFunctionWithBudgetedArg(a[3], state, callCtx, "List.Generate selector")
					if err != nil { return Value{}, false, fmt.Errorf("List.Generate selector at item %d: %w", index, err) }
				}
				advance = true
				conditionEvaluated = false
				return selected, true, nil
			}
			return Value{kind:KindList, listGenerator:generator}, nil
		}),
	}
	for index, function := range functions {
		if function.Name == "List.Generate" {
			functions[index] = typedNativeNames(function, []string{"function", "function", "function", "function"}, "list")
		}
	}
	return functions
}

// textRepeatFunction returns the Text.Repeat intrinsic independently from
// List functions so it is registered only in the Text module.
func textRepeatFunction() *NativeFunction {
	return stdlibFunction("Text.Repeat", []string{"text", "count"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
		text, ok := a[0].Text()
		if !ok { return Value{}, ErrTypeMismatch }
		count, err := listCountArgument(a[1], "Text.Repeat count")
		if err != nil { return Value{}, err }
		if count > maxGeneratedListItems { return Value{}, fmt.Errorf("Text.Repeat count exceeds the %d-item runtime limit", maxGeneratedListItems) }
		if text != "" && count > int64(int(^uint(0)>>1))/int64(len(text)) {
			return Value{}, fmt.Errorf("Text.Repeat result is too large")
		}
		if ctx == nil { ctx = NewEvaluationContext() }
		// Reserve the exact UTF-8 output byte count before allocating.
		outputBytes := int64(len(text)) * count
		if err := ctx.consumeResources(0, outputBytes); err != nil { return Value{}, fmt.Errorf("Text.Repeat: %w", err) }
		return TextValue(strings.Repeat(text, int(count))), nil
	})
}

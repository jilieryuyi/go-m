package runtime

import (
	"fmt"
	"strings"
)

const maxGeneratedListItems = 1_000_000

// listHigherOrderFunctions is retained as the extension point for demand-driven
// list combinators. List.Generate itself is registered by NewStandardLibrary and
// delegates to listGenerateValue so its cancellation semantics stay in one place.
func listHigherOrderFunctions() []*NativeFunction {
	return nil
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

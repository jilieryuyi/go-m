package runtime

import (
	"fmt"
	"strings"
	"unicode"
)

// textAdditionalFunctions contains text operations that work on Unicode code
// points and preserve the runtime's explicit type/error behavior.
func textAdditionalFunctions() []*NativeFunction {
	return []*NativeFunction{
		stdlibFunction("Text.Clean", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, _ := a[0].Text()
			var cleaned strings.Builder
			cleaned.Grow(len(source))
			for _, r := range source {
				if !unicode.IsControl(r) {
					cleaned.WriteRune(r)
				}
			}
			return TextValue(cleaned.String()), nil
		}),
		stdlibFunction("Text.Select", []string{"text", "selectChars"}, nil, func(a []Value, context *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.Select text: %w", ErrTypeMismatch)
			}
			selected := make(map[rune]struct{})
			switch a[1].Kind() {
			case KindText:
				chars, _ := a[1].Text()
				for _, r := range chars {
					selected[r] = struct{}{}
				}
			case KindList:
				items, err := a[1].ListWithContext(context)
				if err != nil {
					return Value{}, fmt.Errorf("Text.Select selectChars: %w", err)
				}
				for index, item := range items {
					chars, ok := item.Text()
					if !ok {
						return Value{}, fmt.Errorf("Text.Select selectChars item %d: %w", index, ErrTypeMismatch)
					}
					for _, r := range chars {
						selected[r] = struct{}{}
					}
				}
			default:
				return Value{}, fmt.Errorf("Text.Select selectChars: %w (expected text or list of text)", ErrTypeMismatch)
			}
			var result strings.Builder
			result.Grow(len(source))
			for _, r := range source {
				if _, keep := selected[r]; keep {
					result.WriteRune(r)
				}
			}
			return TextValue(result.String()), nil
		}),
	}
}

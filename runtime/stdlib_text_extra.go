package runtime

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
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

		stdlibFunction("Text.RemoveRange", []string{"text", "offset", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.RemoveRange text: %w", ErrTypeMismatch)
			}
			offset, err := textIndexArgument(a[1], "Text.RemoveRange offset")
			if err != nil {
				return Value{}, err
			}
			runes := []rune(source)
			if offset > len(runes) {
				return Value{}, fmt.Errorf("Text.RemoveRange: offset %d exceeds text length %d", offset, len(runes))
			}
			count := len(runes) - offset
			if len(a) > 2 && a[2].Kind() != KindNull {
				count, err = textIndexArgument(a[2], "Text.RemoveRange count")
				if err != nil {
					return Value{}, err
				}
			}
			if count > len(runes)-offset {
				count = len(runes) - offset
			}
			result := make([]rune, 0, len(runes)-count)
			result = append(result, runes[:offset]...)
			result = append(result, runes[offset+count:]...)
			return TextValue(string(result)), nil
		}, true),
		stdlibFunction("Text.ReplaceRange", []string{"text", "offset", "count", "newText"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.ReplaceRange text: %w", ErrTypeMismatch)
			}
			offset, err := textIndexArgument(a[1], "Text.ReplaceRange offset")
			if err != nil {
				return Value{}, err
			}
			count, err := textIndexArgument(a[2], "Text.ReplaceRange count")
			if err != nil {
				return Value{}, err
			}
			replacement, ok := a[3].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.ReplaceRange newText: %w", ErrTypeMismatch)
			}
			runes := []rune(source)
			if offset > len(runes) {
				return Value{}, fmt.Errorf("Text.ReplaceRange: offset %d exceeds text length %d", offset, len(runes))
			}
			if count > len(runes)-offset {
				count = len(runes) - offset
			}
			result := make([]rune, 0, len(runes)-count+utf8.RuneCountInString(replacement))
			result = append(result, runes[:offset]...)
			result = append(result, []rune(replacement)...)
			result = append(result, runes[offset+count:]...)
			return TextValue(string(result)), nil
		}),
		stdlibFunction("Text.SplitAny", []string{"text", "separators"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.SplitAny text: %w", ErrTypeMismatch)
			}
			separators, ok := a[1].Text()
			if !ok {
				return Value{}, fmt.Errorf("Text.SplitAny separators: %w", ErrTypeMismatch)
			}
			if separators == "" {
				return ListValue(TextValue(source)), nil
			}
			separatorSet := make(map[rune]struct{})
			for _, r := range separators {
				separatorSet[r] = struct{}{}
			}
			parts := make([]Value, 0, 1)
			var part strings.Builder
			for _, r := range source {
				if _, split := separatorSet[r]; split {
					parts = append(parts, TextValue(part.String()))
					part.Reset()
					continue
				}
				part.WriteRune(r)
			}
			parts = append(parts, TextValue(part.String()))
			return ListValue(parts...), nil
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

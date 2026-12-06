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
		stdlibFunctionWithOptional("Text.PositionOf", []string{"text", "substring", "occurrence"}, []int{2}, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok { return Value{}, fmt.Errorf("Text.PositionOf text: %w", ErrTypeMismatch) }
			substring, ok := a[1].Text()
			if !ok { return Value{}, fmt.Errorf("Text.PositionOf substring: %w", ErrTypeMismatch) }
			occurrence, err := textPositionOccurrence(a)
			if err != nil { return Value{}, err }
			positions := textFindPositions(source, substring)
			return textPositionResult(positions, occurrence), nil
		}),
		stdlibFunctionWithOptional("Text.PositionOfAny", []string{"text", "characters", "occurrence"}, []int{2}, func(a []Value, _ *EvaluationContext) (Value, error) {
			source, ok := a[0].Text()
			if !ok { return Value{}, fmt.Errorf("Text.PositionOfAny text: %w", ErrTypeMismatch) }
			characters, ok := a[1].Text()
			if !ok { return Value{}, fmt.Errorf("Text.PositionOfAny characters: %w", ErrTypeMismatch) }
			occurrence, err := textPositionOccurrence(a)
			if err != nil { return Value{}, err }
			set := make(map[rune]struct{}, utf8.RuneCountInString(characters))
			for _, r := range characters { set[r] = struct{}{} }
			positions := make([]int, 0)
			for index, r := range source {
				if _, found := set[r]; found { positions = append(positions, utf8.RuneCountInString(source[:index])) }
			}
			return textPositionResult(positions, occurrence), nil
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


// Text position occurrence values follow M's Occurrence enum:
// 0 = First, 1 = Last, 2 = All.
func textPositionOccurrence(args []Value) (int, error) {
	if len(args) < 3 || args[2].Kind() == KindNull { return 0, nil }
	n, ok := args[2].Number()
	if !ok || !n.IsInt() || !n.Num().IsInt64() { return 0, fmt.Errorf("text occurrence must be an integer (0=First, 1=Last, 2=All)") }
	value := n.Num().Int64()
	if value < 0 || value > 2 { return 0, fmt.Errorf("unsupported text occurrence %d", value) }
	return int(value), nil
}

func textFindPositions(source, substring string) []int {
	if substring == "" { return []int{0} }
	positions := make([]int, 0)
	for offset := 0; offset <= len(source); {
		found := strings.Index(source[offset:], substring)
		if found < 0 { break }
		offset += found
		positions = append(positions, utf8.RuneCountInString(source[:offset]))
		offset += len(substring)
	}
	return positions
}

func textPositionResult(positions []int, occurrence int) Value {
	if occurrence == 2 {
		values := make([]Value, len(positions))
		for i, position := range positions { values[i] = NumberFromInt64(int64(position)) }
		return ListValue(values...)
	}
	if len(positions) == 0 { return NumberFromInt64(-1) }
	if occurrence == 1 { return NumberFromInt64(int64(positions[len(positions)-1])) }
	return NumberFromInt64(int64(positions[0]))
}


// textFromValue implements the scalar portion of M's Text.From conversion.
// Date/time and culture-specific formatting are deliberately rejected until
// those runtime types and culture data are represented natively.
func textFromValue(args []Value) (Value, error) {
	if len(args) > 1 && args[1].Kind() != KindNull {
		culture, ok := args[1].Text()
		if !ok {
			return Value{}, fmt.Errorf("Text.From: culture must be text or null")
		}
		if !strings.EqualFold(culture, "en-US") &&
			!strings.EqualFold(culture, "en") &&
			!strings.EqualFold(culture, "iv") &&
			!strings.EqualFold(culture, "invariant") {
			return Value{}, fmt.Errorf("Text.From: culture %q is not supported yet", culture)
		}
	}
	value := args[0]
	switch value.Kind() {
	case KindNull:
		return NullValue(), nil
	case KindText:
		return value, nil
	case KindLogical:
		logical, _ := value.Logical()
		if logical {
			return TextValue("true"), nil
		}
		return TextValue("false"), nil
	case KindNumber:
		number, _ := value.Number()
		return TextValue(numberToText(number)), nil
	default:
		return Value{}, fmt.Errorf("Text.From: conversion from %v is not supported", value.Kind())
	}
}

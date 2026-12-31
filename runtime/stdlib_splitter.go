package runtime

import (
	"fmt"
	"strings"
)

func splitterByDelimiter(args []Value, _ *EvaluationContext) (Value, error) {
	delimiter, ok := args[0].Text()
	if !ok || delimiter == "" {
		return Value{}, fmt.Errorf("Splitter.SplitByDelimiter delimiter must be non-empty text")
	}
	quoteStyle := int64(1)
	if len(args) > 1 && args[1].Kind() != KindNull {
		value, valid := args[1].Number()
		if !valid || !value.IsInt() || !value.Num().IsInt64() {
			return Value{}, fmt.Errorf("Splitter quoteStyle must be QuoteStyle.Csv or QuoteStyle.None")
		}
		quoteStyle = value.Num().Int64()
	}
	if quoteStyle != 0 && quoteStyle != 1 {
		return Value{}, fmt.Errorf("Splitter quoteStyle must be QuoteStyle.Csv or QuoteStyle.None")
	}
	return FunctionValue(stdlibFunction("Splitter.SplitByDelimiter.result", []string{"text"}, nil, func(values []Value, _ *EvaluationContext) (Value, error) {
		text, valid := values[0].Text()
		if !valid { return Value{}, ErrTypeMismatch }
		var parts []string
		var err error
		if quoteStyle == 0 { parts = strings.Split(text, delimiter) } else {
			parts, err = splitDelimitedCSV(text, delimiter)
			if err != nil { return Value{}, err }
		}
		items := make([]Value, len(parts))
		for i, part := range parts { items[i] = TextValue(part) }
		return ListValue(items...), nil
	})), nil
}

// splitDelimitedCSV handles quoted fields, doubled quote escapes and delimiters
// of arbitrary length. A quote starts a quoted field only at its first byte.
func splitDelimitedCSV(text, delimiter string) ([]string, error) {
	parts := make([]string, 0, strings.Count(text, delimiter)+1)
	var field strings.Builder
	inQuotes := false
	for i := 0; i < len(text); {
		if inQuotes {
			if text[i] == '"' {
				if i+1 < len(text) && text[i+1] == '"' {
					field.WriteByte('"')
					i += 2
				} else { inQuotes = false; i++ }
			} else { field.WriteByte(text[i]); i++ }
			continue
		}
		if field.Len() == 0 && text[i] == '"' { inQuotes = true; i++; continue }
		if strings.HasPrefix(text[i:], delimiter) {
			parts = append(parts, field.String())
			field.Reset()
			i += len(delimiter)
			continue
		}
		field.WriteByte(text[i])
		i++
	}
	if inQuotes { return nil, fmt.Errorf("Splitter.SplitByDelimiter: unterminated quoted field") }
	return append(parts, field.String()), nil
}

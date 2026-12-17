package runtime

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/jilieryuyi/go-m/semantic"
)

// StandardLibraryVersion identifies the intrinsic module inventory and changes when its public surface expands.
const StandardLibraryVersion = 108

// StandardLibraryModuleNames returns the stable module installation order.
func StandardLibraryModuleNames() []string {
	return []string{"Number", "Logical", "Text", "Date", "Time", "DateTime", "DateTimeZone", "Duration", "List", "Record", "Error", "Value", "Type", "Table", "Splitter", "Order", "BufferMode", "JoinKind", "GroupKind", "RoundingMode", "RelativePosition", "Occurrence", "QuoteStyle", "ExtraValues", "MissingField", "Combiner", "Replacer", "Comparer", "Any", "Decimal", "Currency", "Percentage", "Double", "Single", "Int8", "Int16", "Int32", "Int64", "Binary"}
}

// standardLibraryTypeConstants maps M's built-in type modules such as
// Int64.Type and Text.Type to their primitive types. They mirror
// semantic.staticBuiltinTypeValue so runtime evaluation and static inference
// agree on declared types.
func standardLibraryTypeConstants() map[string]semantic.Type {
	return map[string]semantic.Type{
		"Any":          semantic.AnyType(),
		"Text":         {Kind: semantic.TypePrimitive, Name: "text"},
		"Logical":      {Kind: semantic.TypePrimitive, Name: "logical"},
		"Number":       {Kind: semantic.TypePrimitive, Name: "number"},
		"Decimal":      {Kind: semantic.TypePrimitive, Name: "number"},
		"Currency":     {Kind: semantic.TypePrimitive, Name: "number"},
		"Percentage":   {Kind: semantic.TypePrimitive, Name: "number"},
		"Double":       {Kind: semantic.TypePrimitive, Name: "number"},
		"Single":       {Kind: semantic.TypePrimitive, Name: "number"},
		"Int8":         {Kind: semantic.TypePrimitive, Name: "number"},
		"Int16":        {Kind: semantic.TypePrimitive, Name: "number"},
		"Int32":        {Kind: semantic.TypePrimitive, Name: "number"},
		"Int64":        {Kind: semantic.TypePrimitive, Name: "number"},
		"Date":         {Kind: semantic.TypePrimitive, Name: "date"},
		"Time":         {Kind: semantic.TypePrimitive, Name: "time"},
		"DateTime":     {Kind: semantic.TypePrimitive, Name: "datetime"},
		"DateTimeZone": {Kind: semantic.TypePrimitive, Name: "datetimezone"},
		"Duration":     {Kind: semantic.TypePrimitive, Name: "duration"},
		"Binary":       {Kind: semantic.TypePrimitive, Name: "binary"},
		"Type":         {Kind: semantic.TypePrimitive, Name: "type"},
	}
}

func typeConstantModule(moduleName string, primitive semantic.Type) (Value, error) {
	module, err := RecordValue(RecordField{Name: "Type", Value: TypeValue(primitive)})
	if err != nil {
		return Value{}, err
	}
	return module, nil
}

// NewStandardLibrary builds the initial pure-Go intrinsic module set. Modules
// are exposed as records (for example Number.Abs and List.Transform), matching
// M's qualified library access pattern. Returned values are safe to install in
// more than one independent Environment.
func NewStandardLibrary() (map[string]Value, error) {
	modules := map[string][]*NativeFunction{
		"Number": {

			stdlibFunctionWithOptional("Number.Round", []string{"number", "digits", "roundingMode"}, []int{1, 2}, func(a []Value, _ *EvaluationContext) (Value, error) {
				if a[0].Kind() == KindNull {
					return NullValue(), nil
				}
				n, ok := a[0].Number()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				digits := int64(0)
				if len(a) > 1 && a[1].Kind() != KindNull {
					value, ok := a[1].Number()
					if !ok || !value.IsInt() || !value.Num().IsInt64() {
						return Value{}, fmt.Errorf("Number.Round digits must be an integer in int64 range")
					}
					digits = value.Num().Int64()
				}
				mode := int64(4)
				if len(a) > 2 && a[2].Kind() != KindNull {
					value, ok := a[2].Number()
					if !ok || !value.IsInt() || !value.Num().IsInt64() {
						return Value{}, fmt.Errorf("Number.Round roundingMode must be an integer")
					}
					mode = value.Num().Int64()
				}
				result, err := numberRoundExact(n, digits, mode, 0)
				if err != nil {
					return Value{}, err
				}
				return NumberValue(result), nil
			}),
			stdlibFunctionWithOptional("Number.RoundDown", []string{"number", "digits"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				return numberDirectedRound(a, -1)
			}),
			stdlibFunctionWithOptional("Number.RoundUp", []string{"number", "digits"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				return numberDirectedRound(a, 1)
			}),
			stdlibFunctionWithOptional("Number.Floor", []string{"number"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				n, ok := a[0].Number()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				return NumberValue(new(big.Rat).SetInt(numberFloor(n))), nil
			}),
			stdlibFunctionWithOptional("Number.Ceiling", []string{"number"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				n, ok := a[0].Number()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				return NumberValue(new(big.Rat).SetInt(numberCeiling(n))), nil
			}),
			stdlibFunction("Number.Mod", []string{"number", "divisor"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				x, xok := a[0].Number()
				y, yok := a[1].Number()
				if !xok || !yok {
					return Value{}, ErrTypeMismatch
				}
				if y.Sign() == 0 {
					return Value{}, fmt.Errorf("Number.Mod: divisor must not be zero")
				}
				quotient := new(big.Rat).Quo(x, y)
				integer := new(big.Int).Quo(quotient.Num(), quotient.Denom())
				product := new(big.Rat).Mul(new(big.Rat).SetInt(integer), y)
				return NumberValue(new(big.Rat).Sub(x, product)), nil
			}),
			typedNative(stdlibFunction("Number.Abs", []string{"number"}, numberUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				n, _ := a[0].Number()
				return NumberValue(new(big.Rat).Abs(n)), nil
			}), []semantic.Type{semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}, semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}),
			typedNativeNames(stdlibFunction("Number.Sign", []string{"number"}, numberUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				n, _ := a[0].Number()
				return NumberFromInt64(int64(n.Sign())), nil
			}), []string{"number"}, "number"),
			typedNativeNames(stdlibFunction("Number.Min", []string{"number1", "number2"}, numberBinary, func(a []Value, _ *EvaluationContext) (Value, error) {
				x, _ := a[0].Number()
				y, _ := a[1].Number()
				if x.Cmp(y) <= 0 {
					return NumberValue(x), nil
				}
				return NumberValue(y), nil
			}), []string{"number", "number"}, "number"),
			typedNativeNames(stdlibFunction("Number.Max", []string{"number1", "number2"}, numberBinary, func(a []Value, _ *EvaluationContext) (Value, error) {
				x, _ := a[0].Number()
				y, _ := a[1].Number()
				if x.Cmp(y) >= 0 {
					return NumberValue(x), nil
				}
				return NumberValue(y), nil
			}), []string{"number", "number"}, "number"),
			stdlibFunctionWithOptional("Number.FromText", []string{"text", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				return numberFromTextValue(a)
			}),
			stdlibFunctionWithOptional("Number.From", []string{"value", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) { return numberFromValue(a) }),
			stdlibFunctionWithOptional("Number.ToText", []string{"number", "format", "culture"}, []int{1, 2}, func(a []Value, _ *EvaluationContext) (Value, error) { return numberToTextValue(a) }),
		},
		"Date": {
			stdlibFunctionWithOptional("Date.FromText", []string{"text", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				text, ok := a[0].Text()
				if !ok {
					return Value{}, fmt.Errorf("Date.FromText: text must be text")
				}
				culture := ""
				if len(a) > 1 && a[1].Kind() != KindNull {
					culture, ok = a[1].Text()
					if !ok {
						return Value{}, fmt.Errorf("Date.FromText: culture must be text or null")
					}
				}
				temporal, err := ParseDateText(text, culture)
				if err != nil {
					return Value{}, fmt.Errorf("Date.FromText: %w", err)
				}
				return TemporalValue(temporal)
			}),
			stdlibFunctionWithOptional("Date.From", []string{"value", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				if a[0].Kind() == KindNull {
					return NullValue(), nil
				}
				if temporal, ok := a[0].Temporal(); ok {
					value, _ := temporal.Time()
					converted, err := NewDate(value.Year(), value.Month(), value.Day())
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(converted)
				}
				if text, ok := a[0].Text(); ok {
					culture := ""
					if len(a) > 1 && a[1].Kind() != KindNull {
						culture, ok = a[1].Text()
						if !ok {
							return Value{}, ErrTypeMismatch
						}
					}
					temporal, err := ParseDateText(text, culture)
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(temporal)
				}
				if number, ok := a[0].Number(); ok {
					converted, err := temporalDateFromNumber(number)
					if err != nil {
						return Value{}, fmt.Errorf("Date.From: %w", err)
					}
					return TemporalValue(converted)
				}
				return Value{}, fmt.Errorf("Date.From: unsupported source kind %d", a[0].Kind())
			}),
		},
		"Time": {
			stdlibFunction("Time.FromText", []string{"text"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				text, ok := a[0].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				temporal, err := ParseTimeText(text)
				if err != nil {
					return Value{}, fmt.Errorf("Time.FromText: %w", err)
				}
				return TemporalValue(temporal)
			}),
			stdlibFunction("Time.From", []string{"value"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				if a[0].Kind() == KindNull {
					return NullValue(), nil
				}
				if temporal, ok := a[0].Temporal(); ok {
					value, _ := temporal.Time()
					converted, err := NewTime(value.Hour(), value.Minute(), value.Second(), value.Nanosecond())
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(converted)
				}
				if number, ok := a[0].Number(); ok {
					converted, err := temporalTimeFromNumberDays(number)
					if err != nil {
						return Value{}, fmt.Errorf("Time.From: %w", err)
					}
					return TemporalValue(converted)
				}
				if text, ok := a[0].Text(); ok {
					temporal, err := ParseTimeText(text)
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(temporal)
				}
				return Value{}, fmt.Errorf("Time.From: unsupported source kind %d", a[0].Kind())
			}),
		},
		"DateTime": {
			stdlibFunctionWithOptional("DateTime.FromText", []string{"text", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				text, ok := a[0].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				culture := ""
				if len(a) > 1 && a[1].Kind() != KindNull {
					culture, ok = a[1].Text()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
				}
				temporal, err := ParseDateTimeText(text, culture)
				if err != nil {
					return Value{}, fmt.Errorf("DateTime.FromText: %w", err)
				}
				return TemporalValue(temporal)
			}),
			stdlibFunctionWithOptional("DateTime.From", []string{"value", "culture"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if a[0].Kind() == KindNull {
					return NullValue(), nil
				}
				if temporal, ok := a[0].Temporal(); ok {
					value, _ := temporal.Time()
					if temporal.Kind() == TemporalDateTimeZone {
						value = value.In(ctx.TemporalConversionContext().location())
					}
					converted, err := NewDateTime(value)
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(converted)
				}
				if text, ok := a[0].Text(); ok {
					culture := "invariant"
					if len(a) > 1 && a[1].Kind() != KindNull {
						var valid bool
						culture, valid = a[1].Text()
						if !valid {
							return Value{}, fmt.Errorf("DateTime.From: culture must be text or null")
						}
					}
					temporal, err := ParseDateTimeText(text, culture)
					if err != nil {
						return Value{}, err
					}
					return TemporalValue(temporal)
				}
				if number, ok := a[0].Number(); ok {
					converted, err := temporalDateTimeFromNumber(number)
					if err != nil {
						return Value{}, fmt.Errorf("DateTime.From: %w", err)
					}
					return TemporalValue(converted)
				}
				return Value{}, fmt.Errorf("DateTime.From: unsupported source kind %d", a[0].Kind())
			}),
		},
		"DateTimeZone": {
			stdlibFunction("DateTimeZone.FromText", []string{"text"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				text, ok := a[0].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				temporal, err := ParseDateTimeZoneText(text)
				if err != nil {
					return Value{}, fmt.Errorf("DateTimeZone.FromText: %w", err)
				}
				return TemporalValue(temporal)
			}),
			stdlibFunctionWithOptional("DateTimeZone.From", []string{"value", "culture"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if a[0].Kind() == KindNull {
					return NullValue(), nil
				}
				conversionContext := ctx.TemporalConversionContext()
				if temporal, ok := a[0].Temporal(); ok {
					converted, err := DateTimeZoneFromTemporal(temporal, conversionContext)
					if err != nil {
						return Value{}, fmt.Errorf("DateTimeZone.From: %w", err)
					}
					return TemporalValue(converted)
				}
				if text, ok := a[0].Text(); ok {
					culture := "invariant"
					if len(a) > 1 && a[1].Kind() != KindNull {
						var valid bool
						culture, valid = a[1].Text()
						if !valid {
							return Value{}, fmt.Errorf("DateTimeZone.From: culture must be text or null")
						}
					}
					converted, err := ParseDateTimeZoneTextWithCultureAndContext(text, culture, conversionContext)
					if err != nil {
						return Value{}, fmt.Errorf("DateTimeZone.From: %w", err)
					}
					return TemporalValue(converted)
				}
				if number, ok := a[0].Number(); ok {
					datetime, err := temporalDateTimeFromNumber(number)
					if err != nil {
						return Value{}, fmt.Errorf("DateTimeZone.From: %w", err)
					}
					converted, err := DateTimeZoneFromTemporal(datetime, conversionContext)
					if err != nil {
						return Value{}, fmt.Errorf("DateTimeZone.From: %w", err)
					}
					return TemporalValue(converted)
				}
				return Value{}, fmt.Errorf("DateTimeZone.From: unsupported source kind %d", a[0].Kind())
			}),
		},
		"Comparer": {
			comparerFunction("Comparer.Ordinal", false),
			comparerFunction("Comparer.OrdinalIgnoreCase", true),
		},
		"Logical": {
			typedNativeNames(stdlibFunction("Logical.Not", []string{"logical"}, logicalUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				v, _ := a[0].Logical()
				return LogicalValue(!v), nil
			}), []string{"logical"}, "logical"),
			stdlibFunction("Logical.From", []string{"value"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				if a[0].Kind() != KindLogical {
					return Value{}, fmt.Errorf("%w: Logical.From requires a logical value", ErrTypeMismatch)
				}
				return a[0], nil
			}),
			typedNativeNames(stdlibFunction("Logical.ToText", []string{"logical"}, logicalUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				v, _ := a[0].Logical()
				if v {
					return TextValue("true"), nil
				}
				return TextValue("false"), nil
			}), []string{"logical"}, "text"),
		},
		"Text": {
			typedNative(stdlibFunction("Text.Length", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				return NumberFromInt64(int64(utf8.RuneCountInString(s))), nil
			}), []semantic.Type{semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}}, semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}),
			typedNativeNames(stdlibFunction("Text.Upper", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				return TextValue(strings.ToUpper(s)), nil
			}), []string{"text"}, "text"),
			typedNativeNames(stdlibFunction("Text.Lower", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				return TextValue(strings.ToLower(s)), nil
			}), []string{"text"}, "text"),
			typedNativeNames(stdlibFunction("Text.Trim", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				return TextValue(strings.TrimSpace(s)), nil
			}), []string{"text"}, "text"),
			stdlibFunction("Text.Contains", []string{"text", "substring"}, textBinary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				part, _ := a[1].Text()
				return LogicalValue(strings.Contains(s, part)), nil
			}),
			stdlibFunction("Text.StartsWith", []string{"text", "substring"}, textBinary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				part, _ := a[1].Text()
				return LogicalValue(strings.HasPrefix(s, part)), nil
			}),
			stdlibFunction("Text.EndsWith", []string{"text", "substring"}, textBinary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				part, _ := a[1].Text()
				return LogicalValue(strings.HasSuffix(s, part)), nil
			}),
			stdlibFunction("Text.Combine", []string{"texts", "separator"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				items, err := a[0].ListWithContext(ctx)
				if err != nil {
					return Value{}, err
				}
				separator := ""
				if len(a) > 1 && a[1].Kind() != KindNull {
					var ok bool
					separator, ok = a[1].Text()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
				}
				parts := make([]string, len(items))
				for i, item := range items {
					part, ok := item.Text()
					if !ok {
						return Value{}, fmt.Errorf("%w: Text.Combine item %d is not text", ErrTypeMismatch, i)
					}
					parts[i] = part
				}
				return TextValue(strings.Join(parts, separator)), nil
			}, true),

			stdlibFunction("Text.Start", []string{"text", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				count, err := textIndexArgument(a[1], "Text.Start count")
				if err != nil {
					return Value{}, err
				}
				runes := []rune(s)
				if count > len(runes) {
					count = len(runes)
				}
				return TextValue(string(runes[:count])), nil
			}),
			stdlibFunction("Text.End", []string{"text", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				count, err := textIndexArgument(a[1], "Text.End count")
				if err != nil {
					return Value{}, err
				}
				runes := []rune(s)
				if count > len(runes) {
					count = len(runes)
				}
				return TextValue(string(runes[len(runes)-count:])), nil
			}),
			stdlibFunction("Text.Insert", []string{"text", "index", "newText"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				index, err := textIndexArgument(a[1], "Text.Insert index")
				if err != nil {
					return Value{}, err
				}
				insert, _ := a[2].Text()
				runes := []rune(s)
				if index > len(runes) {
					return Value{}, fmt.Errorf("Text.Insert: index %d exceeds text length %d", index, len(runes))
				}
				out := make([]rune, 0, len(runes)+utf8.RuneCountInString(insert))
				out = append(out, runes[:index]...)
				out = append(out, []rune(insert)...)
				out = append(out, runes[index:]...)
				return TextValue(string(out)), nil
			}),

			stdlibFunction("Text.Range", []string{"text", "offset", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				offset, err := textIndexArgument(a[1], "Text.Range offset")
				if err != nil {
					return Value{}, err
				}
				runes := []rune(s)
				if offset > len(runes) {
					return Value{}, fmt.Errorf("Text.Range: offset %d exceeds text length %d", offset, len(runes))
				}
				count := len(runes) - offset
				if len(a) > 2 && a[2].Kind() != KindNull {
					count, err = textIndexArgument(a[2], "Text.Range count")
					if err != nil {
						return Value{}, err
					}
				}
				if count > len(runes)-offset {
					count = len(runes) - offset
				}
				return TextValue(string(runes[offset : offset+count])), nil
			}, true),
			stdlibFunction("Text.Remove", []string{"text", "removeChars"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				remove := map[rune]struct{}{}
				switch a[1].Kind() {
				case KindText:
					chars, _ := a[1].Text()
					for _, r := range chars {
						remove[r] = struct{}{}
					}
				case KindList:
					items, err := a[1].ListWithContext(ctx)
					if err != nil {
						return Value{}, err
					}
					for i, item := range items {
						char, ok := item.Text()
						if !ok {
							return Value{}, fmt.Errorf("%w: Text.Remove item %d must be text", ErrTypeMismatch, i)
						}
						for _, r := range char {
							remove[r] = struct{}{}
						}
					}
				default:
					return Value{}, fmt.Errorf("%w: Text.Remove removeChars must be text or list", ErrTypeMismatch)
				}
				out := make([]rune, 0, utf8.RuneCountInString(s))
				for _, r := range s {
					if _, found := remove[r]; !found {
						out = append(out, r)
					}
				}
				return TextValue(string(out)), nil
			}),
			stdlibFunction("Text.Replace", []string{"text", "old", "new"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				old, _ := a[1].Text()
				newText, _ := a[2].Text()
				return TextValue(strings.ReplaceAll(s, old, newText)), nil
			}),
			stdlibFunction("Text.PadStart", []string{"text", "count", "pad"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				count, err := textIndexArgument(a[1], "Text.PadStart count")
				if err != nil {
					return Value{}, err
				}
				pad := " "
				if len(a) > 2 && a[2].Kind() != KindNull {
					pad, _ = a[2].Text()
				}
				return textPad(s, count, pad, true)
			}, true),
			stdlibFunction("Text.PadEnd", []string{"text", "count", "pad"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				count, err := textIndexArgument(a[1], "Text.PadEnd count")
				if err != nil {
					return Value{}, err
				}
				pad := " "
				if len(a) > 2 && a[2].Kind() != KindNull {
					pad, _ = a[2].Text()
				}
				return textPad(s, count, pad, false)
			}, true),
			stdlibFunction("Text.Split", []string{"text", "separator"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, ok := a[0].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				separator, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				parts := strings.Split(s, separator)
				values := make([]Value, len(parts))
				for i, part := range parts {
					values[i] = TextValue(part)
				}
				return ListValue(values...), nil
			}),
			stdlibFunctionWithOptional("Text.BeforeDelimiter", []string{"text", "delimiter", "index"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return textDelimiterPart(a, ctx, false)
			}),
			stdlibFunctionWithOptional("Text.AfterDelimiter", []string{"text", "delimiter", "index"}, []int{2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return textDelimiterPart(a, ctx, true)
			}),
			stdlibFunctionWithOptional("Text.BetweenDelimiters", []string{"text", "startDelimiter", "endDelimiter", "startIndex", "endIndex"}, []int{3, 4}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return textBetweenDelimiters(a, ctx)
			}),
			stdlibFunction("Text.ToList", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				runes := []rune(s)
				values := make([]Value, len(runes))
				for i, r := range runes {
					values[i] = TextValue(string(r))
				}
				return ListValue(values...), nil
			}),
			stdlibFunction("Text.Reverse", []string{"text"}, textUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				s, _ := a[0].Text()
				runes := []rune(s)
				for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
					runes[i], runes[j] = runes[j], runes[i]
				}
				return TextValue(string(runes)), nil
			}),

			stdlibFunctionWithOptional("Text.From", []string{"value", "culture"}, []int{1}, func(a []Value, _ *EvaluationContext) (Value, error) {
				return textFromValue(a)
			}),
		},
		"List": {
			stdlibFunction("List.Combine", []string{"lists"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if segments, ok := a[0].List(); ok {
					if combined, known := listConcatValue(segments); known {
						return combined, nil
					}
				}
				outer, err := NewListIterator(a[0], ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.Combine input list: %w", err)
				}
				var inner *ListIterator
				var outerIndex int64
				generator := &listGeneratorData{}
				generator.next = func(callCtx *EvaluationContext, _ int64) (Value, bool, error) {
					for {
						if callCtx == nil {
							callCtx = NewEvaluationContext()
						}
						if inner != nil {
							item, ok, nextErr := inner.NextWithContext(callCtx)
							if nextErr != nil {
								wrapped := fmt.Errorf("List.Combine input %d: %w", outerIndex-1, nextErr)
								if isTransientEvaluationError(nextErr) {
									return Value{}, false, wrapped
								}
								return Value{}, false, finishListStreamIterators(&inner, &outer, wrapped, "List.Combine")
							}
							if ok {
								return item, true, nil
							}
							if closeErr := finishListStreamIterator(&inner, nil, "List.Combine inner"); closeErr != nil {
								return Value{}, false, finishListStreamIterator(&outer, closeErr, "List.Combine outer")
							}
						}
						segment, ok, nextErr := outer.NextWithContext(callCtx)
						if nextErr != nil {
							wrapped := fmt.Errorf("List.Combine input %d: %w", outerIndex, nextErr)
							if isTransientEvaluationError(nextErr) {
								return Value{}, false, wrapped
							}
							return Value{}, false, finishListStreamIterator(&outer, wrapped, "List.Combine outer")
						}
						if !ok {
							if closeErr := finishListStreamIterator(&outer, nil, "List.Combine outer"); closeErr != nil {
								return Value{}, false, closeErr
							}
							return Value{}, false, nil
						}
						segmentIterator, iteratorErr := NewListIterator(segment, callCtx)
						if iteratorErr != nil {
							wrapped := fmt.Errorf("List.Combine input %d must be a list: %w", outerIndex, iteratorErr)
							return Value{}, false, finishListStreamIterator(&outer, wrapped, "List.Combine outer")
						}
						outerIndex++
						inner = segmentIterator
					}
				}
				return Value{kind: KindList, listGenerator: generator}, nil
			}),
			stdlibFunction("List.Zip", []string{"lists"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				sources, err := a[0].ListWithContext(ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.Zip input list: %w", err)
				}
				if len(sources) == 0 {
					return ListValue(), nil
				}
				iterators := make([]*ListIterator, len(sources))
				closeIterators := func(terminalErr error) error {
					result := terminalErr
					for index := range iterators {
						if iterators[index] == nil {
							continue
						}
						if closeErr := iterators[index].Close(); closeErr != nil {
							result = errors.Join(result, fmt.Errorf("List.Zip input %d iterator close: %w", index, closeErr))
						}
						iterators[index] = nil
					}
					return result
				}
				limit := int64(-1)
				for sourceIndex, source := range sources {
					iterator, iteratorErr := NewListIterator(source, ctx)
					if iteratorErr != nil {
						return Value{}, closeIterators(fmt.Errorf("List.Zip input %d must be a list: %w", sourceIndex, iteratorErr))
					}
					iterators[sourceIndex] = iterator
					if remaining := iterator.Remaining(); remaining >= 0 && (limit < 0 || remaining < limit) {
						limit = remaining
					}
				}
				pending := make([]Value, len(sources))
				hasPending := make([]bool, len(sources))
				finished := false
				generator := &listGeneratorData{}
				generator.next = func(callCtx *EvaluationContext, index int64) (Value, bool, error) {
					if finished {
						return Value{}, false, nil
					}
					if callCtx == nil {
						callCtx = NewEvaluationContext()
					}
					if err := callCtx.HostContext().Err(); err != nil {
						return Value{}, false, err
					}
					if limit >= 0 && index >= limit {
						finished = true
						for i := range pending {
							pending[i] = Value{}
							hasPending[i] = false
						}
						return Value{}, false, closeIterators(nil)
					}
					for sourceIndex, iterator := range iterators {
						if hasPending[sourceIndex] {
							continue
						}
						if iterator == nil {
							finished = true
							return Value{}, false, closeIterators(nil)
						}
						item, ok, nextErr := iterator.NextWithContext(callCtx)
						if nextErr != nil {
							wrapped := fmt.Errorf("List.Zip input %d item %d: %w", sourceIndex, index, nextErr)
							if isTransientEvaluationError(nextErr) {
								return Value{}, false, wrapped
							}
							finished = true
							for i := range pending {
								pending[i] = Value{}
								hasPending[i] = false
							}
							return Value{}, false, closeIterators(wrapped)
						}
						if !ok {
							finished = true
							for i := range pending {
								pending[i] = Value{}
								hasPending[i] = false
							}
							return Value{}, false, closeIterators(nil)
						}
						pending[sourceIndex] = item
						hasPending[sourceIndex] = true
					}
					if err := reserveListOutputBytes(callCtx, 2*int64(len(sources)), "List.Zip"); err != nil {
						return Value{}, false, err
					}
					items := append([]Value(nil), pending...)
					for i := range pending {
						pending[i] = Value{}
						hasPending[i] = false
					}
					return ListValue(items...), true, nil
				}
				return Value{kind: KindList, listGenerator: generator}, nil
			}),
			stdlibFunctionWithOptional("List.Generate", []string{"initial", "condition", "next", "selector"}, []int{3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return listGenerateValue(a, ctx)
			}),
			typedNativeNames(stdlibFunction("List.Accumulate", []string{"list", "seed", "accumulator"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return listAccumulateValue(a[0], a[1], a[2], ctx)
			}), []string{"list", "any", "function"}, "any"),
			typedNativeNames(stdlibFunction("List.AllTrue", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				iterator, err := NewListIterator(a[0], ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.AllTrue: %w", err)
				}
				defer iterator.Close()
				for index := int64(0); ; index++ {
					item, ok, nextErr := iterator.NextWithContext(ctx)
					if nextErr != nil {
						return Value{}, fmt.Errorf("List.AllTrue item %d: %w", index, nextErr)
					}
					if !ok {
						return LogicalValue(true), nil
					}
					value, logical := item.Logical()
					if !logical {
						return Value{}, fmt.Errorf("List.AllTrue item %d: %w: expected logical value", index, ErrTypeMismatch)
					}
					if !value {
						return LogicalValue(false), nil
					}
				}
			}), []string{"list"}, "logical"),
			typedNativeNames(stdlibFunction("List.AnyTrue", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				iterator, err := NewListIterator(a[0], ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.AnyTrue: %w", err)
				}
				defer iterator.Close()
				for index := int64(0); ; index++ {
					item, ok, nextErr := iterator.NextWithContext(ctx)
					if nextErr != nil {
						return Value{}, fmt.Errorf("List.AnyTrue item %d: %w", index, nextErr)
					}
					if !ok {
						return LogicalValue(false), nil
					}
					value, logical := item.Logical()
					if !logical {
						return Value{}, fmt.Errorf("List.AnyTrue item %d: %w: expected logical value", index, ErrTypeMismatch)
					}
					if value {
						return LogicalValue(true), nil
					}
				}
			}), []string{"list"}, "logical"),
			typedNativeNames(stdlibFunction("List.MatchesAll", []string{"list", "condition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return listMatchesValue(a[0], a[1], ctx, true)
			}), []string{"list", "function"}, "logical"),
			typedNativeNames(stdlibFunction("List.MatchesAny", []string{"list", "condition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return listMatchesValue(a[0], a[1], ctx, false)
			}), []string{"list", "function"}, "logical"),
			typedNativeNames(stdlibFunction("List.Reverse", []string{"list"}, listUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				length, err := a[0].ListLengthWithContext(ctx)
				if err != nil {
					return Value{}, fmt.Errorf("List.Reverse: %w", err)
				}
				return listReverseView(a[0], length), nil
			}), []string{"list"}, "list"),
			typedNativeNames(stdlibFunction("List.TransformMany", []string{"list", "collectionTransform", "resultTransform"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if a[0].Kind() != KindList {
					return Value{}, fmt.Errorf("%w: List.TransformMany expects a list", ErrTypeMismatch)
				}
				if a[1].Kind() != KindFunction {
					return Value{}, fmt.Errorf("%w: List.TransformMany collectionTransform expects a function", ErrTypeMismatch)
				}
				if a[2].Kind() != KindFunction {
					return Value{}, fmt.Errorf("%w: List.TransformMany resultTransform expects a function", ErrTypeMismatch)
				}
				return listTransformManyValue(a[0], a[1], a[2], ctx), nil
			}), []string{"list", "function", "function"}, "list"),
			typedNative(stdlibFunction("List.Transform", []string{"list", "transform"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if a[0].Kind() != KindList {
					return Value{}, fmt.Errorf("%w: List.Transform expects a list", ErrTypeMismatch)
				}
				if a[0].listGenerator != nil {
					source := a[0]
					transforms := []Value{a[1]}
					if existing := a[0].listGenerator.transformPipelineSnapshot(); existing != nil {
						source = existing.source
						transforms = make([]Value, 0, len(existing.transforms)+1)
						transforms = append(transforms, existing.transforms...)
						transforms = append(transforms, a[1])
					}
					return listTransformPipelineValue(source, transforms), nil
				}
				length, ok := a[0].ListLength()
				if !ok {
					return Value{}, fmt.Errorf("%w: List.Transform expects a list", ErrTypeMismatch)
				}
				return listViewValue(a[0], 0, 1, length, &a[1]), nil
			}), []semantic.Type{semantic.Type{Kind: semantic.TypePrimitive, Name: "list"}, semantic.Type{Kind: semantic.TypePrimitive, Name: "function"}}, semantic.Type{Kind: semantic.TypePrimitive, Name: "list"}),
			typedNative(stdlibFunction("List.Select", []string{"list", "selection"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return listSelectValue(a[0], a[1], ctx)
			}), []semantic.Type{semantic.Type{Kind: semantic.TypePrimitive, Name: "list"}, semantic.Type{Kind: semantic.TypePrimitive, Name: "function"}}, semantic.Type{Kind: semantic.TypePrimitive, Name: "list"}),
		},

		"Splitter": {
			stdlibFunction("Splitter.SplitByNothing", nil, nil, func(_ []Value, _ *EvaluationContext) (Value, error) {
				return FunctionValue(stdlibFunction("Splitter.SplitByNothing.result", []string{"value"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
					return ListValue(a[0]), nil
				})), nil
			}),
			stdlibFunctionWithOptional("Splitter.SplitByDelimiter", []string{"delimiter", "quoteStyle"}, []int{1}, splitterByDelimiter),
			stdlibFunctionWithOptional("Splitter.SplitTextByDelimiter", []string{"delimiter", "quoteStyle"}, []int{1}, splitterByDelimiter),
		},

		"Combiner": {
			stdlibFunctionWithOptional("Combiner.CombineTextByDelimiter", []string{"delimiter", "quoteStyle"}, []int{1}, combinerTextByDelimiter),
		},
		"Replacer": {
			stdlibFunction("Replacer.ReplaceValue", []string{"value", "old", "new"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				if mValuesEqual(a[0], a[1]) {
					return a[2], nil
				}
				return a[0], nil
			}),
			stdlibFunction("Replacer.ReplaceText", []string{"text", "old", "new"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				source, ok := a[0].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				old, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				replacement, ok := a[2].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				return TextValue(strings.ReplaceAll(source, old, replacement)), nil
			}),
		},
		"Table": {
			&NativeFunction{Name: "Table.First", Parameters: []NativeParameter{{Name: "table"}, {Name: "defaultValue", Optional: true}}, PresenceAware: tableFirst},
			&NativeFunction{Name: "Table.Last", Parameters: []NativeParameter{{Name: "table"}, {Name: "defaultValue", Optional: true}}, PresenceAware: tableLast},
			stdlibFunction("Table.TransformRows", []string{"table", "transform"}, nil, tableTransformRows),
			stdlibFunction("Table.InsertRows", []string{"table", "offset", "rows"}, nil, tableInsertRows),
			stdlibFunction("Table.ReplaceRows", []string{"table", "offset", "count", "rows"}, nil, tableReplaceRows),
			stdlibFunctionWithOptional("Table.RemoveRows", []string{"table", "offset", "count"}, []int{2}, tableRemoveRows),
			tableSplitAtNativeFunction(),
			stdlibFunctionWithOptional("Table.Pivot", []string{"table", "pivotValues", "attributeColumn", "valueColumn", "aggregationFunction"}, []int{4}, tablePivot),
			stdlibFunctionWithOptional("Table.Contains", []string{"table", "value", "equationCriteria"}, []int{2}, tableContains),
			stdlibFunctionWithOptional("Table.ContainsAny", []string{"table", "rows", "equationCriteria"}, []int{2}, tableContainsAny),
			stdlibFunctionWithOptional("Table.ContainsAll", []string{"table", "rows", "equationCriteria"}, []int{2}, tableContainsAll),
			stdlibFunctionWithOptional("Table.RemoveMatchingRows", []string{"table", "rows", "equationCriteria"}, []int{2}, tableRemoveMatchingRows),
			stdlibFunctionWithOptional("Table.ReplaceMatchingRows", []string{"table", "replacements", "equationCriteria"}, []int{2}, tableReplaceMatchingRows),
			stdlibFunction("Table.ColumnCount", []string{"table"}, tableUnary, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, _ := a[0].Table()
				return NumberFromInt64(int64(table.ColumnCount())), nil
			}),
			stdlibFunction("Table.IsEmpty", []string{"table"}, tableUnary, tableIsEmpty),
			stdlibFunctionWithOptional("Table.Transpose", []string{"table", "columns"}, []int{1}, tableTranspose),
			stdlibFunctionWithOptional("Table.Combine", []string{"tables", "columns"}, []int{1}, tableCombine),
			stdlibFunction("Table.ToRows", []string{"table"}, tableUnary, tableToRows),
			stdlibFunctionWithOptional("Table.PromoteHeaders", []string{"table", "options"}, []int{1}, tablePromoteHeaders),
			stdlibFunction("Table.DemoteHeaders", []string{"table"}, tableUnary, tableDemoteHeaders),
			stdlibFunction("Table.ToColumns", []string{"table"}, tableUnary, tableToColumns),
			stdlibFunctionWithOptional("Table.FromRows", []string{"rows", "columns"}, []int{1}, tableFromRows),
			stdlibFunctionWithOptional("Table.FromRecords", []string{"records", "columns", "missingField"}, []int{1, 2}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				if len(a) == 0 || a[0].Kind() != KindList {
					return Value{}, fmt.Errorf("Table.FromRecords records: %w", ErrTypeMismatch)
				}
				var columns []string
				explicitColumns := false
				if len(a) > 1 && a[1].Kind() != KindNull {
					var err error
					columns, err = textList(a[1], ctx)
					if err != nil {
						return Value{}, fmt.Errorf("Table.FromRecords columns: %w", err)
					}
					explicitColumns = true
				}
				missingField := missingFieldError
				if len(a) > 2 && a[2].Kind() != KindNull {
					number, ok := a[2].Number()
					if !ok || !number.IsInt() || !number.Num().IsInt64() {
						return Value{}, fmt.Errorf("Table.FromRecords missingField must be an integer")
					}
					missingField = number.Num().Int64()
				}
				table, err := TableFromRecordsValueWithOptions(a[0], columns, explicitColumns, missingField, ctx)
				if err != nil {
					return Value{}, err
				}
				return TableValue(table), nil
			}),
			stdlibFunction("Table.FirstValue", []string{"table"}, tableUnary, func(a []Value, ctx *EvaluationContext) (result Value, resultErr error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, fmt.Errorf("Table.FirstValue: %w", ErrTypeMismatch)
				}
				if ctx == nil {
					ctx = NewEvaluationContext()
				}
				iterator, err := table.Iterate()
				if err != nil {
					return Value{}, fmt.Errorf("Table.FirstValue: %w", err)
				}
				defer func() {
					if closeErr := iterator.Close(); closeErr != nil {
						closeErr = fmt.Errorf("Table.FirstValue iterator close: %w", closeErr)
						if resultErr == nil {
							resultErr = closeErr
						} else {
							resultErr = errors.Join(resultErr, closeErr)
						}
					}
				}()
				row, present, err := iterator.Next(ctx)
				if err != nil {
					return Value{}, err
				}
				if !present {
					return NullValue(), nil
				}
				field, fieldErr := row.RecordFieldAtWithContext(0, ctx)
				if fieldErr != nil {
					if count, known := row.RecordFieldCount(); known && count == 0 {
						return NullValue(), nil
					}
					return Value{}, fieldErr
				}
				return field.Value, nil
			}),
			stdlibFunctionWithOptional("Table.FromColumns", []string{"columns", "tableType"}, []int{1}, tableFromColumns),
			stdlibFunctionWithOptional("Table.FromList", []string{"list", "splitter", "columns", "default", "extraValues"}, []int{1, 2, 3, 4}, tableFromList),
			stdlibFunctionWithOptional("Table.SplitColumn", []string{"table", "sourceColumn", "splitter", "columnNames", "default", "extraValues"}, []int{3, 4, 5}, tableSplitColumn),
			stdlibFunctionWithOptional("Table.ReorderColumns", []string{"table", "columnOrder", "missingField"}, []int{2}, tableReorderColumns),
			stdlibFunction("Table.Unpivot", []string{"table", "pivotColumns", "attributeColumn", "valueColumn"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return tableUnpivot(a, ctx, false)
			}),
			stdlibFunction("Table.UnpivotOtherColumns", []string{"table", "pivotColumns", "attributeColumn", "valueColumn"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return tableUnpivot(a, ctx, true)
			}),
			stdlibFunction("Table.DuplicateColumn", []string{"table", "columnName", "newColumnName"}, nil, tableDuplicateColumn),
			stdlibFunction("Table.RowCount", []string{"table"}, tableUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, _ := a[0].Table()
				count, err := table.CountRows(ctx)
				if err != nil {
					return Value{}, err
				}
				return NumberFromInt64(count), nil
			}),
			stdlibFunctionWithOptional("Table.Buffer", []string{"table", "options"}, []int{1}, tableBuffer),
			stdlibFunction("Table.StopFolding", []string{"table"}, tableUnary, tableStopFolding),
			stdlibFunction("Table.View", []string{"table", "handlers"}, nil, tableView),
			stdlibFunction("Table.Column", []string{"table", "column"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				column, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				return table.ColumnValues(column)
			}),
			stdlibFunction("Table.HasColumns", []string{"table", "columns"}, nil, tableHasColumns),
			stdlibFunction("Table.ColumnsOfType", []string{"table", "listOfTypes"}, nil, tableColumnsOfType),
			stdlibFunction("Table.Schema", []string{"table"}, tableUnary, tableSchema),
			stdlibFunction("Table.ColumnNames", []string{"table"}, tableUnary, tableColumnNames),
			stdlibFunction("Table.ToRecords", []string{"table"}, tableUnary, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, _ := a[0].Table()
				return table.ToRecordsWithContext(ctx)
			}),
			stdlibFunctionWithOptional("Table.ToList", []string{"table", "combiner"}, []int{1}, tableToList),
			stdlibFunction("Table.SelectRows", []string{"table", "condition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				result, err := tableViewApplyOperation(table, tableViewHandlerValue(table, "OnSelectRows"), a[1], ctx, func() (*Table, error) {
					return table.SelectRowsLazy(a[1])
				})
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunctionWithOptional("Table.AddColumn", []string{"table", "newColumnName", "columnGenerator", "columnType"}, []int{3}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				name, ok := a[1].Text()
				if !ok {
					return Value{}, fmt.Errorf("Table.AddColumn newColumnName must be text")
				}
				var columnType *semantic.Type
				if len(a) > 3 && a[3].Kind() != KindNull {
					typeInfo, typeOK := a[3].TypeInfo()
					if !typeOK {
						return Value{}, fmt.Errorf("Table.AddColumn columnType must be a type value or null")
					}
					columnType = &typeInfo
				}
				result, err := table.AddColumnTypedLazy(name, columnType, a[2])
				if err != nil {
					return Value{}, err
				}
				result.planOperation = "AddColumn"
				result.planDetails = name
				result.planSources = []*Table{table}

				result.columnLineage = tableGeneratedColumnLineage(table, result.columns, name, a[2])
				return TableValue(result), nil
			}),
			stdlibFunctionWithOptional("Table.TransformColumnTypes", []string{"table", "transformOperations", "culture", "missingField"}, []int{2, 3}, tableTransformColumnTypes),
			stdlibFunctionWithOptional("Table.TransformColumns", []string{"table", "transformOperations", "defaultTransformation", "missingField"}, []int{2, 3}, tableTransformColumns),
			stdlibFunctionWithOptional("Table.TransformColumnNames", []string{"table", "nameGenerator", "options"}, []int{2}, tableTransformColumnNames),
			stdlibFunction("Table.FillDown", []string{"table", "columns"}, nil, tableFillDown),
			stdlibFunction("Table.FillUp", []string{"table", "columns"}, nil, tableFillUp),
			stdlibFunctionWithOptional("Table.ExpandRecordColumn", []string{"table", "column", "fieldNames", "newColumnNames"}, []int{3}, tableExpandRecordColumn),
			stdlibFunction("Table.ExpandListColumn", []string{"table", "column"}, nil, tableExpandListColumn),
			stdlibFunction("Table.ReplaceValue", []string{"table", "oldValue", "newValue", "replacer", "columnsToSearch"}, nil, tableReplaceValue),
			stdlibFunction("Table.AggregateTableColumn", []string{"table", "column", "aggregations"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				column, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				pairs, err := a[2].ListWithContext(ctx)
				if err != nil {
					return Value{}, err
				}
				aggregations := make([]TableAggregation, len(pairs))
				for i, pair := range pairs {
					parts, pairErr := pair.ListWithContext(ctx)
					if pairErr != nil {
						return Value{}, pairErr
					}
					if len(parts) != 2 && len(parts) != 3 {
						return Value{}, fmt.Errorf("aggregation %d must contain name, function and optional type", i)
					}
					name, nameOK := parts[0].Text()
					if !nameOK || parts[1].Kind() != KindFunction {
						return Value{}, fmt.Errorf("aggregation %d requires a text name and function", i)
					}
					aggregations[i] = TableAggregation{Name: name, Function: parts[1]}
					if len(parts) == 3 && parts[2].Kind() != KindNull {
						aggregations[i].TypeName = parts[2].String()
					}
				}
				result, err := table.AggregateTableColumn(ctx, column, aggregations)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunctionWithOptional("Table.Group", []string{"table", "key", "aggregatedColumns", "groupKind", "comparer"}, []int{3, 4}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				keys, err := textListOrSingle(a[1], ctx)
				if err != nil {
					return Value{}, err
				}
				pairs, err := a[2].ListWithContext(ctx)
				if err != nil {
					return Value{}, err
				}
				aggregations := make([]TableAggregation, len(pairs))
				for i, pair := range pairs {
					parts, pairErr := pair.ListWithContext(ctx)
					if pairErr != nil {
						return Value{}, pairErr
					}
					if len(parts) != 2 && len(parts) != 3 {
						return Value{}, fmt.Errorf("Table.Group aggregation %d must contain name, function and optional type", i)
					}
					name, nameOK := parts[0].Text()
					if !nameOK {
						return Value{}, fmt.Errorf("Table.Group aggregation %d name must be text", i)
					}
					if parts[1].Kind() != KindFunction {
						return Value{}, fmt.Errorf("Table.Group aggregation %d expression must be a function", i)
					}
					aggregations[i] = TableAggregation{Name: name, Function: parts[1]}
					if len(parts) == 3 && parts[2].Kind() != KindNull {
						aggregations[i].TypeName = parts[2].String()
					}
				}
				kind := GroupKindGlobal
				if len(a) > 3 && a[3].Kind() != KindNull {
					number, ok := a[3].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					switch number.RatString() {
					case "0":
						kind = GroupKindGlobal
					case "1":
						kind = GroupKindLocal
					default:
						return Value{}, fmt.Errorf("unsupported GroupKind value %s", number.RatString())
					}
				}
				comparer := Value{}
				if len(a) > 4 && a[4].Kind() != KindNull {
					if a[4].Kind() != KindFunction {
						return Value{}, fmt.Errorf("Table.Group comparer must be a function or null")
					}
					comparer = a[4]
				}
				var result *Table
				if comparer.Kind() == KindFunction {
					result, err = table.GroupLazyWithComparer(keys, aggregations, kind, comparer)
				} else if kind == GroupKindLocal {
					// Local grouping can stream contiguous runs with bounded
					// state; global grouping remains a blocking lazy operator.
					result, err = table.GroupLocalStreaming(keys, aggregations)
				} else {
					result, err = table.GroupLazy(keys, aggregations, kind)
				}
				if err != nil {
					return Value{}, err
				}
				if comparer.Kind() != KindFunction {
					keyValues := make([]Value, len(keys))
					for i, key := range keys {
						keyValues[i] = TextValue(key)
					}
					aggregateValues := make([]Value, len(pairs))
					for i, pair := range pairs {
						parts, pairErr := pair.ListWithContext(ctx)
						if pairErr != nil {
							return Value{}, pairErr
						}
						typeValue := TypeValue(semantic.AnyType())
						if len(parts) == 3 && parts[2].Kind() != KindNull {
							typeValue = parts[2]
						}
						aggregate, recordErr := RecordValue(
							RecordField{Name: "Name", Value: parts[0]},
							RecordField{Name: "Function", Value: parts[1]},
							RecordField{Name: "Type", Value: typeValue},
						)
						if recordErr != nil {
							return Value{}, recordErr
						}
						aggregateValues[i] = aggregate
					}
					handled, ok, handlerErr := tableViewTryOperationWithArgs(table, tableViewHandlerValue(table, "OnGroup"), []Value{ListValue(keyValues...), ListValue(aggregateValues...)}, result.columns, ctx)
					if handlerErr != nil {
						return Value{}, handlerErr
					}
					if ok {
						result = handled
					}
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.Join", []string{"table1", "key1", "table2", "key2", "joinKind"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				left, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				right, ok := a[2].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				leftKeys, err := textListOrSingle(a[1], ctx)
				if err != nil {
					return Value{}, err
				}
				rightKeys, err := textListOrSingle(a[3], ctx)
				if err != nil {
					return Value{}, err
				}
				kind := JoinKindInner
				if len(a) > 4 && a[4].Kind() != KindNull {
					number, ok := a[4].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					switch number.RatString() {
					case "0":
						kind = JoinKindInner
					case "1":
						kind = JoinKindLeftOuter
					case "2":
						kind = JoinKindRightOuter
					case "3":
						kind = JoinKindFullOuter
					case "4":
						kind = JoinKindLeftAnti
					case "5":
						kind = JoinKindRightAnti
					case "6":
						kind = JoinKindLeftSemi
					case "7":
						kind = JoinKindRightSemi
					default:
						return Value{}, fmt.Errorf("unsupported JoinKind value %s", number.RatString())
					}
				}
				kindValue := NumberFromInt64(int64(kind))
				result, err := tableViewApplyJoin(left, right, leftKeys, rightKeys, kind, kindValue, ctx, func() (*Table, error) {
					return left.Join(ctx, right, leftKeys, rightKeys, kind)
				})
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}, true),
			stdlibFunctionWithOptional("Table.NestedJoin", []string{"table1", "key1", "table2", "key2", "newColumnName", "joinKind", "keyEqualityComparers"}, []int{5, 6}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				left, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				right, ok := a[2].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				leftKeys, err := textListOrSingle(a[1], ctx)
				if err != nil {
					return Value{}, err
				}
				rightKeys, err := textListOrSingle(a[3], ctx)
				if err != nil {
					return Value{}, err
				}
				name, ok := a[4].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				kind := JoinKindLeftOuter
				if len(a) > 5 && a[5].Kind() != KindNull {
					number, ok := a[5].Number()
					if !ok {
						return Value{}, ErrTypeMismatch
					}
					switch number.RatString() {
					case "0":
						kind = JoinKindInner
					case "1":
						kind = JoinKindLeftOuter
					case "2":
						kind = JoinKindRightOuter
					case "3":
						kind = JoinKindFullOuter
					case "4":
						kind = JoinKindLeftAnti
					case "5":
						kind = JoinKindRightAnti
					case "6":
						kind = JoinKindLeftSemi
					default:
						return Value{}, fmt.Errorf("unsupported NestedJoin JoinKind value %s", number.RatString())
					}
				}
				var comparers []Value
				if len(a) > 6 && a[6].Kind() != KindNull {
					comparers, err = a[6].ListWithContext(ctx)
					if err != nil {
						return Value{}, fmt.Errorf("Table.NestedJoin keyEqualityComparers: %w", err)
					}
				}
				result, err := left.NestedJoin(ctx, right, leftKeys, rightKeys, name, kind, comparers)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.ExpandTableColumn", []string{"table", "column", "columnNames", "newColumnNames"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				column, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				selected, err := textListOrSingle(a[2], ctx)
				if err != nil {
					return Value{}, err
				}
				var output []string
				if len(a) > 3 && a[3].Kind() != KindNull {
					output, err = textListOrSingle(a[3], ctx)
					if err != nil {
						return Value{}, err
					}
				}
				result, err := table.ExpandTableColumn(ctx, column, selected, output)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}, true),
			stdlibFunction("Table.Sort", []string{"table", "comparisonCriteria", "defaultComparer"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, _ := a[0].Table()
				criteria, err := tableSortCriteria(a[1], ctx)
				if err != nil {
					return Value{}, err
				}
				result, err := table.SortBy(ctx, criteria, a[2])
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}, true),
			stdlibFunction("Table.ReverseRows", []string{"table"}, tableUnary, tableReverseRows),
			stdlibFunctionWithOptional("Table.Range", []string{"table", "offset", "count"}, []int{2}, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				offset, err := tableWindowCount(a[1], "Table.Range offset")
				if err != nil {
					return Value{}, err
				}
				count := -1
				if len(a) > 2 && a[2].Kind() != KindNull {
					count, err = tableWindowCount(a[2], "Table.Range count")
					if err != nil {
						return Value{}, err
					}
				}
				result, err := table.RangeRowsLazy(offset, count)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.AlternateRows", []string{"table", "offset", "count", "repeatInterval"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				offset, err := tableWindowCount(a[1], "Table.AlternateRows offset")
				if err != nil {
					return Value{}, err
				}
				count, err := tableWindowCount(a[2], "Table.AlternateRows count")
				if err != nil {
					return Value{}, err
				}
				repeatInterval, err := tableWindowCount(a[3], "Table.AlternateRows repeatInterval")
				if err != nil {
					return Value{}, err
				}
				result, err := table.AlternateRowsLazy(offset, count, repeatInterval)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.FirstN", []string{"table", "countOrCondition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				var result *Table
				var err error
				if a[1].Kind() == KindFunction {
					result, err = table.FirstNRowsByConditionLazy(a[1])
				} else {
					count, countErr := tableWindowCount(a[1], "Table.FirstN")
					if countErr != nil {
						return Value{}, countErr
					}
					result, err = tableViewApplyOperation(table, tableViewHandlerValue(table, "OnTake"), NumberFromInt64(int64(count)), ctx, func() (*Table, error) {
						return table.TakeRowsLazy(count)
					})
				}
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.Skip", []string{"table", "countOrCondition"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				var result *Table
				var err error
				if a[1].Kind() == KindFunction {
					result, err = table.SkipRowsByConditionLazy(a[1])
				} else {
					count, countErr := tableWindowCount(a[1], "Table.Skip")
					if countErr != nil {
						return Value{}, countErr
					}
					result, err = tableViewApplyOperation(table, tableViewHandlerValue(table, "OnSkip"), NumberFromInt64(int64(count)), ctx, func() (*Table, error) {
						return table.SkipRowsLazy(count)
					})
				}
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.LastN", []string{"table", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				count, err := tableWindowCount(a[1], "Table.LastN")
				if err != nil {
					return Value{}, err
				}
				result, err := table.LastNRowsLazy(count)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.RemoveFirstN", []string{"table", "countOrCondition"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				var result *Table
				var err error
				if a[1].Kind() == KindFunction {
					result, err = table.SkipRowsByConditionLazy(a[1])
				} else {
					var count int
					count, err = tableWindowCount(a[1], "Table.RemoveFirstN")
					if err == nil {
						result, err = table.RemoveFirstNRowsLazy(count)
					}
				}
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunction("Table.RemoveLastN", []string{"table", "count"}, nil, func(a []Value, _ *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, ErrTypeMismatch
				}
				count, err := tableWindowCount(a[1], "Table.RemoveLastN")
				if err != nil {
					return Value{}, err
				}
				result, err := table.RemoveLastNRowsLazy(count)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunctionWithOptional("Table.AddIndexColumn", []string{"table", "newColumnName", "initialValue", "increment", "columnType"}, []int{2, 3, 4}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok || table == nil {
					return Value{}, fmt.Errorf("Table.AddIndexColumn table: %w", ErrTypeMismatch)
				}
				name, ok := a[1].Text()
				if !ok {
					return Value{}, fmt.Errorf("Table.AddIndexColumn newColumnName must be text")
				}
				initial, increment := int64(0), int64(1)
				if len(a) > 2 && a[2].Kind() != KindNull {
					number, numberOK := a[2].Number()
					if !numberOK || !number.IsInt() || !number.Num().IsInt64() {
						return Value{}, fmt.Errorf("Table.AddIndexColumn initialValue must be an integer in int64 range")
					}
					initial = number.Num().Int64()
				}
				if len(a) > 3 && a[3].Kind() != KindNull {
					number, numberOK := a[3].Number()
					if !numberOK || !number.IsInt() || !number.Num().IsInt64() {
						return Value{}, fmt.Errorf("Table.AddIndexColumn increment must be an integer in int64 range")
					}
					increment = number.Num().Int64()
				}
				var columnType *semantic.Type
				if len(a) > 4 && a[4].Kind() != KindNull {
					typeInfo, typeOK := a[4].TypeInfo()
					if !typeOK {
						return Value{}, fmt.Errorf("Table.AddIndexColumn columnType must be a type value or null")
					}
					columnType = &typeInfo
				}
				result, err := table.AddIndexColumnWithType(ctx, name, initial, increment, columnType)
				if err != nil {
					return Value{}, err
				}
				return TableValue(result), nil
			}),
			stdlibFunctionWithOptional("Table.SelectColumns", []string{"table", "columns", "missingField"}, []int{2}, tableSelectColumns),
			stdlibFunctionWithOptional("Table.RemoveColumns", []string{"table", "columns", "missingField"}, []int{2}, tableRemoveColumns),
			stdlibFunctionWithOptional("Table.RenameColumns", []string{"table", "renames", "missingField"}, []int{2}, tableRenameColumns),
			stdlibFunctionWithOptional("Table.Distinct", []string{"table", "equationCriteria"}, []int{1}, func(a []Value, ctx *EvaluationContext) (Value, error) {
				table, ok := a[0].Table()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				var result *Table
				var err error
				if len(a) > 1 && a[1].Kind() == KindFunction {
					result, err = table.DistinctLazyWithComparer(a[1])
				} else {
					var keys []string
					if len(a) > 1 && a[1].Kind() != KindNull {
						keys, err = textList(a[1], ctx)
						if err != nil {
							return Value{}, fmt.Errorf("Table.Distinct equationCriteria: %w", err)
						}
						if len(keys) == 0 {
							return Value{}, fmt.Errorf("Table.Distinct equationCriteria must not be empty")
						}
					}
					if err == nil {
						columns := keys
						if len(columns) == 0 {
							columns = make([]string, len(table.columns))
							for i, column := range table.columns {
								columns[i] = column.Name
							}
						}
						values := make([]Value, len(columns))
						for i, name := range columns {
							values[i] = TextValue(name)
						}
						argument := ListValue(values...)
						result, err = tableViewApplyOperation(table, tableViewHandlerValue(table, "OnDistinct"), argument, ctx, func() (*Table, error) {
							return table.DistinctLazy(keys...)
						})
					}
				}
				if err != nil {
					return Value{}, err
				}
				if result == nil {
					return Value{}, fmt.Errorf("Table.Distinct produced no table")
				}
				return TableValue(result), nil
			}),
		},
		"Record": {

			stdlibFunction("Record.AddField", []string{"record", "field", "value"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				name, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				fields, err := recordFieldThunks(a[0], ctx)
				if err != nil {
					return Value{}, err
				}
				for _, field := range fields {
					if field.Name == name {
						return Value{}, fmt.Errorf("Record.AddField: field %q already exists", name)
					}
				}
				value := a[2]
				fields = append(fields, LazyRecordField{Name: name, Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return value, nil })})
				return lazyRecordValue(fields), nil
			}),
			stdlibFunctionWithOptional("Record.RemoveFields", []string{"record", "fields", "missingField"}, []int{2}, recordRemoveFields),
			stdlibFunctionWithOptional("Record.SelectFields", []string{"record", "fields", "missingField"}, []int{2}, recordSelectFields),
			stdlibFunctionWithOptional("Record.RenameFields", []string{"record", "renames", "missingField"}, []int{2}, recordRenameFields),
			stdlibFunction("Record.Combine", []string{"records"}, listUnary, recordCombine),
			stdlibFunction("Record.Field", []string{"record", "field"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				name, ok := a[1].Text()
				if !ok {
					return Value{}, ErrTypeMismatch
				}
				value, found, err := a[0].FieldWithContext(name, ctx)
				if err != nil {
					return Value{}, err
				}
				if !found {
					return Value{}, fmt.Errorf("record field %q not found", name)
				}
				return value, nil
			}),
			stdlibFunction("Record.HasFields", []string{"record", "field"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				return recordHasFieldsValue(a, ctx)
			}),
			stdlibFunction("Record.FieldNames", []string{"record"}, nil, func(a []Value, ctx *EvaluationContext) (Value, error) {
				names, err := recordFieldNames(a, ctx)
				if err != nil {
					return Value{}, err
				}
				return listValueOwned(names), nil
			}),
		},
	}

	modules["List"] = append(modules["List"], standardListFunctions()...)
	modules["Record"] = append(modules["Record"], recordAdvancedFunctions()...)
	modules["Record"] = append(modules["Record"], recordLazyFunctions()...)

	orderModule, err := RecordValue(
		RecordField{Name: "Ascending", Value: NumberFromInt64(0)},
		RecordField{Name: "Descending", Value: NumberFromInt64(1)},
	)
	if err != nil {
		return nil, err
	}

	modules["Number"] = append(modules["Number"], numberIntegerFunctions()...)
	modules["List"] = append(modules["List"], listAdditionalFunctions()...)
	// List.First and List.Last are registered from listLazyFunctions so an
	// unused optional default is never evaluated.
	for _, function := range listElementFunctions() {
		if function.Name == "List.First" || function.Name == "List.Last" {
			continue
		}
		modules["List"] = append(modules["List"], function)
	}
	modules["List"] = append(modules["List"], listLazyFunctions()...)
	modules["List"] = append(modules["List"], listSliceFunctions()...)
	modules["List"] = append(modules["List"], listHigherOrderFunctions()...)
	modules["Text"] = append(modules["Text"], textRepeatFunction())
	modules["Text"] = append(modules["Text"], textAdditionalFunctions()...)
	modules["Error"] = errorStandardLibraryFunctions()
	modules["Value"] = valueTypeStandardLibraryFunctions()
	modules["Type"] = append(typeOnlyStandardLibraryFunctions(), typeConstructionStandardLibraryFunctions()...)

	typeConstants := standardLibraryTypeConstants()
	result := make(map[string]Value, len(modules))
	for moduleName, functions := range temporalStandardLibraryModules() {
		modules[moduleName] = append(modules[moduleName], functions...)
	}

	for moduleName, functions := range modules {
		functions = applyStandardLibrarySignatures(functions)
		fields := make([]RecordField, 0, len(functions)+1)
		for _, function := range functions {
			fields = append(fields, RecordField{Name: function.Name[strings.IndexByte(function.Name, '.')+1:], Value: FunctionValue(function)})
		}
		if primitive, ok := typeConstants[moduleName]; ok {
			fields = append(fields, RecordField{Name: "Type", Value: TypeValue(primitive)})
		}
		module, err := RecordValue(fields...)
		if err != nil {
			return nil, err
		}
		result[moduleName] = module
	}
	for moduleName, primitive := range typeConstants {
		if _, exists := result[moduleName]; exists {
			continue
		}
		module, err := RecordValue(RecordField{Name: "Type", Value: TypeValue(primitive)})
		if err != nil {
			return nil, err
		}
		result[moduleName] = module
	}
	result["Order"] = orderModule
	bufferModeModule, err := RecordValue(
		RecordField{Name: "Eager", Value: NumberFromInt64(0)},
		RecordField{Name: "Delayed", Value: NumberFromInt64(1)},
	)
	if err != nil {
		return nil, err
	}
	result["BufferMode"] = bufferModeModule
	joinKindModule, err := RecordValue(
		RecordField{Name: "Inner", Value: NumberFromInt64(int64(JoinKindInner))},
		RecordField{Name: "LeftOuter", Value: NumberFromInt64(int64(JoinKindLeftOuter))},
		RecordField{Name: "RightOuter", Value: NumberFromInt64(int64(JoinKindRightOuter))},
		RecordField{Name: "FullOuter", Value: NumberFromInt64(int64(JoinKindFullOuter))},
		RecordField{Name: "LeftAnti", Value: NumberFromInt64(int64(JoinKindLeftAnti))},
		RecordField{Name: "RightAnti", Value: NumberFromInt64(int64(JoinKindRightAnti))},
		RecordField{Name: "LeftSemi", Value: NumberFromInt64(int64(JoinKindLeftSemi))},
		RecordField{Name: "RightSemi", Value: NumberFromInt64(int64(JoinKindRightSemi))},
	)
	if err != nil {
		return nil, err
	}
	result["JoinKind"] = joinKindModule
	groupKindModule, err := RecordValue(
		RecordField{Name: "Global", Value: NumberFromInt64(int64(GroupKindGlobal))},
		RecordField{Name: "Local", Value: NumberFromInt64(int64(GroupKindLocal))},
	)
	if err != nil {
		return nil, err
	}
	result["GroupKind"] = groupKindModule
	roundingModeModule, err := RecordValue(
		RecordField{Name: "Up", Value: NumberFromInt64(0)},
		RecordField{Name: "Down", Value: NumberFromInt64(1)},
		RecordField{Name: "AwayFromZero", Value: NumberFromInt64(2)},
		RecordField{Name: "TowardZero", Value: NumberFromInt64(3)},
		RecordField{Name: "ToEven", Value: NumberFromInt64(4)},
	)
	if err != nil {
		return nil, err
	}
	result["RoundingMode"] = roundingModeModule
	relativePositionModule, err := RecordValue(
		RecordField{Name: "FromStart", Value: NumberFromInt64(0)},
		RecordField{Name: "FromEnd", Value: NumberFromInt64(1)},
	)
	if err != nil {
		return nil, err
	}
	result["RelativePosition"] = relativePositionModule
	occurrenceModule, err := RecordValue(
		RecordField{Name: "First", Value: NumberFromInt64(0)},
		RecordField{Name: "Last", Value: NumberFromInt64(1)},
		RecordField{Name: "All", Value: NumberFromInt64(2)},
	)
	if err != nil {
		return nil, err
	}
	result["Occurrence"] = occurrenceModule
	quoteStyleModule, err := RecordValue(
		RecordField{Name: "Csv", Value: NumberFromInt64(1)},
		RecordField{Name: "None", Value: NumberFromInt64(0)},
	)
	if err != nil {
		return nil, err
	}
	result["QuoteStyle"] = quoteStyleModule
	extraValuesModule, err := RecordValue(
		RecordField{Name: "List", Value: NumberFromInt64(0)},
		RecordField{Name: "Error", Value: NumberFromInt64(1)},
		RecordField{Name: "Ignore", Value: NumberFromInt64(2)},
	)
	if err != nil {
		return nil, err
	}
	result["ExtraValues"] = extraValuesModule
	missingFieldModule, err := RecordValue(
		RecordField{Name: "Error", Value: NumberFromInt64(0)},
		RecordField{Name: "Ignore", Value: NumberFromInt64(1)},
		RecordField{Name: "UseNull", Value: NumberFromInt64(2)},
	)
	if err != nil {
		return nil, err
	}
	result["MissingField"] = missingFieldModule
	return result, nil
}

type nativeSignatureSpec struct {
	parameters []string
	result     string
}

func applyStandardLibrarySignatures(functions []*NativeFunction) []*NativeFunction {
	specs := map[string]nativeSignatureSpec{
		"Number.IntegerDivide":       {[]string{"number?", "number?"}, "number?"},
		"Number.Round":               {[]string{"number?", "any", "any"}, "number?"},
		"Number.RoundDown":           {[]string{"number?", "any"}, "number?"},
		"Number.RoundUp":             {[]string{"number?", "any"}, "number?"},
		"Time.Add":                   {[]string{"time", "duration"}, "time"},
		"Time.From":                  {[]string{"any"}, "time"},
		"Date.From":                  {[]string{"any", "any"}, "date"},
		"Date.ToRecord":              {[]string{"date"}, "record"},
		"Date.FromRecord":            {[]string{"record"}, "date"},
		"Date.Day":                   {[]string{"date"}, "number"},
		"Date.Month":                 {[]string{"date"}, "number"},
		"Date.Year":                  {[]string{"date"}, "number"},
		"Date.DayOfYear":             {[]string{"date"}, "number"},
		"Date.DaysInMonth":           {[]string{"date"}, "number"},
		"Date.QuarterOfYear":         {[]string{"date"}, "number"},
		"Date.StartOfMonth":          {[]string{"any"}, "any"},
		"Date.EndOfMonth":            {[]string{"any"}, "any"},
		"Date.StartOfYear":           {[]string{"any"}, "any"},
		"Date.EndOfYear":             {[]string{"any"}, "any"},
		"Date.WeekOfYear":            {[]string{"date", "any"}, "number"},
		"Date.WeekOfMonth":           {[]string{"date", "any"}, "number"},
		"Date.AddQuarters":           {[]string{"any", "number"}, "any"},
		"Time.ToRecord":              {[]string{"time"}, "record"},
		"Time.FromRecord":            {[]string{"record"}, "time"},
		"DateTime.ToRecord":          {[]string{"datetime"}, "record"},
		"DateTime.FromRecord":        {[]string{"record"}, "datetime"},
		"DateTimeZone.ToRecord":      {[]string{"datetimezone"}, "record"},
		"DateTimeZone.FromRecord":    {[]string{"record"}, "datetimezone"},
		"Time.Hour":                  {[]string{"time"}, "number"},
		"Time.Minute":                {[]string{"time"}, "number"},
		"Time.Second":                {[]string{"time"}, "number"},
		"DateTime.Date":              {[]string{"datetime"}, "date"},
		"DateTime.Time":              {[]string{"datetime"}, "time"},
		"DateTimeZone.Date":          {[]string{"datetimezone"}, "date"},
		"DateTimeZone.Time":          {[]string{"datetimezone"}, "time"},
		"DateTimeZone.ZoneHours":     {[]string{"datetimezone"}, "number"},
		"DateTimeZone.ZoneMinutes":   {[]string{"datetimezone"}, "number"},
		"DateTimeZone.ToUtc":         {[]string{"datetimezone"}, "datetimezone"},
		"DateTimeZone.ToLocal":       {[]string{"datetimezone"}, "datetimezone"},
		"Date.AddWeeks":              {[]string{"any", "number"}, "any"},
		"Date.StartOfWeek":           {[]string{"any", "any"}, "any"},
		"Date.EndOfWeek":             {[]string{"any", "any"}, "any"},
		"Date.StartOfQuarter":        {[]string{"any"}, "any"},
		"Date.EndOfQuarter":          {[]string{"any"}, "any"},
		"Date.StartOfDay":            {[]string{"any"}, "any"},
		"Date.EndOfDay":              {[]string{"any"}, "any"},
		"Date.DayOfWeek":             {[]string{"date", "any"}, "number"},
		"DateTime.From":              {[]string{"any"}, "datetime"},
		"Number.IsEven":              {[]string{"number"}, "logical"},
		"Number.IsOdd":               {[]string{"number"}, "logical"},
		"Number.Factorial":           {[]string{"number?"}, "number?"},
		"Number.Combinations":        {[]string{"number?", "number?"}, "number?"},
		"Number.Permutations":        {[]string{"number?", "number?"}, "number?"},
		"Number.FromText":            {[]string{"text", "any"}, "number"},
		"Number.From":                {[]string{"any", "any"}, "number?"},
		"Number.ToText":              {[]string{"number?", "any", "any"}, "text?"},
		"Text.Contains":              {[]string{"text", "text"}, "logical"},
		"Text.StartsWith":            {[]string{"text", "text"}, "logical"},
		"Text.EndsWith":              {[]string{"text", "text"}, "logical"},
		"Text.Combine":               {[]string{"list", "any"}, "text"},
		"Text.Start":                 {[]string{"text", "number"}, "text"},
		"Text.End":                   {[]string{"text", "number"}, "text"},
		"Text.Range":                 {[]string{"text", "number", "any"}, "text"},
		"Text.Insert":                {[]string{"text", "number", "text"}, "text"},
		"Text.Remove":                {[]string{"text", "any"}, "text"},
		"Text.Replace":               {[]string{"text", "text", "text"}, "text"},
		"Text.PadStart":              {[]string{"text", "number", "any"}, "text"},
		"Text.PadEnd":                {[]string{"text", "number", "any"}, "text"},
		"Text.Split":                 {[]string{"text", "text"}, "list"},
		"Text.BeforeDelimiter":       {[]string{"text", "text", "any"}, "text"},
		"Text.AfterDelimiter":        {[]string{"text", "text", "any"}, "text"},
		"Text.BetweenDelimiters":     {[]string{"text", "text", "text", "any", "any"}, "text"},
		"Text.ToList":                {[]string{"text"}, "list"},
		"Text.Reverse":               {[]string{"text"}, "text"},
		"Text.From":                  {[]string{"any", "any"}, "text?"},
		"List.Contains":              {[]string{"list", "any", "any"}, "logical"},
		"List.ContainsAll":           {[]string{"list", "list", "any"}, "logical"},
		"List.ContainsAny":           {[]string{"list", "list", "any"}, "logical"},
		"Record.Field":               {[]string{"record", "text"}, "any"},
		"Record.HasFields":           {[]string{"record", "any"}, "logical"},
		"Record.FieldNames":          {[]string{"record"}, "list"},
		"Record.AddField":            {[]string{"record", "text", "any"}, "record"},
		"Record.RemoveFields":        {[]string{"record", "any", "any"}, "record"},
		"Record.SelectFields":        {[]string{"record", "any", "any"}, "record"},
		"Record.RenameFields":        {[]string{"record", "list", "any"}, "record"},
		"Record.Combine":             {[]string{"list"}, "record"},
		"Value.Metadata":             {[]string{"any"}, "record"},
		"Value.RemoveMetadata":       {[]string{"any"}, "any"},
		"Value.ReplaceMetadata":      {[]string{"any", "record"}, "any"},
		"Error.Record":               {[]string{"text", "text", "any"}, "record"},
		"Error.Reason":               {[]string{"record"}, "text"},
		"Error.Message":              {[]string{"record"}, "text"},
		"Error.Detail":               {[]string{"record"}, "any"},
		"Table.InsertRows":           {[]string{"table", "number", "list"}, "table"},
		"Table.ReplaceRows":          {[]string{"table", "number", "number", "list"}, "table"},
		"Table.RemoveRows":           {[]string{"table", "number", "any"}, "table"},
		"Table.SplitAt":              {[]string{"table", "number"}, "list"},
		"Table.Pivot":                {[]string{"table", "list", "text", "text", "any"}, "table"},
		"Table.ReverseRows":          {[]string{"table"}, "table"},
		"Table.ColumnCount":          {[]string{"table"}, "number"},
		"Table.IsEmpty":              {[]string{"table"}, "logical"},
		"Table.Transpose":            {[]string{"table", "any"}, "table"},
		"Table.Combine":              {[]string{"list", "any"}, "table"},
		"Table.ToRows":               {[]string{"table"}, "list"},
		"Table.PromoteHeaders":       {[]string{"table", "any"}, "table"},
		"Table.DemoteHeaders":        {[]string{"table"}, "table"},
		"Table.ToColumns":            {[]string{"table"}, "list"},
		"Table.FromRows":             {[]string{"list", "any"}, "table"},
		"Table.FromRecords":          {[]string{"list", "any", "any"}, "table"},
		"Table.FirstValue":           {[]string{"table"}, "any"},
		"Table.First":                {[]string{"table", "any"}, "any"},
		"Table.Last":                 {[]string{"table", "any"}, "any"},
		"Table.FromColumns":          {[]string{"list", "any"}, "table"},
		"Table.FromList":             {[]string{"list", "any", "any", "any", "any"}, "table"},
		"Table.SplitColumn":          {[]string{"table", "text", "any", "any", "any", "any"}, "table"},
		"Table.ReorderColumns":       {[]string{"table", "any", "any"}, "table"},
		"Table.Unpivot":              {[]string{"table", "list", "text", "text"}, "table"},
		"Table.UnpivotOtherColumns":  {[]string{"table", "list", "text", "text"}, "table"},
		"Table.DuplicateColumn":      {[]string{"table", "text", "text"}, "table"},
		"Table.RowCount":             {[]string{"table"}, "number"},
		"List.Generate":              {[]string{"function", "function", "function", "function"}, "list"},
		"Table.Buffer":               {[]string{"table", "any"}, "table"},
		"Table.Column":               {[]string{"table", "text"}, "list"},
		"Table.HasColumns":           {[]string{"table", "any"}, "logical"},
		"Table.ColumnsOfType":        {[]string{"table", "list"}, "list"},
		"Table.Schema":               {[]string{"table"}, "table"},
		"Table.ColumnNames":          {[]string{"table"}, "list"},
		"Table.ToRecords":            {[]string{"table"}, "list"},
		"Table.ToList":               {[]string{"table", "any"}, "list"},
		"Table.SelectRows":           {[]string{"table", "function"}, "table"},
		"Table.AddColumn":            {[]string{"table", "text", "function", "any"}, "table"},
		"Table.TransformColumnTypes": {[]string{"table", "list", "any", "any"}, "table"},
		"Table.TransformColumns":     {[]string{"table", "list", "any", "any"}, "table"},
		"Table.TransformColumnNames": {[]string{"table", "function", "any"}, "table"},
		"Table.FillDown":             {[]string{"table", "any"}, "table"},
		"Table.FillUp":               {[]string{"table", "any"}, "table"},
		"Table.ExpandRecordColumn":   {[]string{"table", "text", "any", "any"}, "table"},
		"Table.ExpandListColumn":     {[]string{"table", "text"}, "table"},
		"Table.ExpandTableColumn":    {[]string{"table", "text", "any", "any"}, "table"},
		"Table.ReplaceValue":         {[]string{"table", "any", "any", "function", "any"}, "table"},
		"Table.AggregateTableColumn": {[]string{"table", "text", "list"}, "table"},
		"Table.Group":                {[]string{"table", "any", "list", "any", "any"}, "table"},
		"Table.Join":                 {[]string{"table", "any", "table", "any", "any"}, "table"},
		"Table.NestedJoin":           {[]string{"table", "any", "table", "any", "text", "any", "any"}, "table"},
		"Table.Contains":             {[]string{"table", "any", "any"}, "logical"},
		"Table.ContainsAny":          {[]string{"table", "list", "any"}, "logical"},
		"Table.ContainsAll":          {[]string{"table", "list", "any"}, "logical"},
		"Table.RemoveMatchingRows":   {[]string{"table", "list", "any"}, "table"},
		"Table.ReplaceMatchingRows":  {[]string{"table", "list", "any"}, "table"},
		"Table.Sort":                 {[]string{"table", "any", "any"}, "table"},
		"Table.Range":                {[]string{"table", "number", "any"}, "table"},
		"Table.AlternateRows":        {[]string{"table", "number", "number", "number"}, "table"},
		"Table.FirstN":               {[]string{"table", "any"}, "table"},
		"Table.Skip":                 {[]string{"table", "any"}, "table"},
		"Table.LastN":                {[]string{"table", "number"}, "table"},
		"Table.RemoveFirstN":         {[]string{"table", "any"}, "table"},
		"Table.RemoveLastN":          {[]string{"table", "number"}, "table"},
		"Table.AddIndexColumn":       {[]string{"table", "text", "number", "number", "type"}, "table"},
		"Table.SelectColumns":        {[]string{"table", "any", "any"}, "table"},
		"Table.RemoveColumns":        {[]string{"table", "any", "any"}, "table"},
		"Table.RenameColumns":        {[]string{"table", "list", "any"}, "table"},
		"Table.Distinct":             {[]string{"table", "any"}, "table"},
	}
	for index, function := range functions {
		if function == nil {
			continue
		}
		if spec, ok := specs[function.Name]; ok && len(function.Parameters) == len(spec.parameters) {
			functions[index] = typedNativeNames(function, spec.parameters, spec.result)
		}
	}
	return applyGenericStandardLibrarySignatures(functions)
}

// applyGenericStandardLibrarySignatures installs the semantic registry's
// generic contracts over the legacy primitive signatures. Runtime execution
// metadata and optional-parameter flags remain owned by the runtime descriptor;
// only the declared parameter/return types are replaced.
func applyGenericStandardLibrarySignatures(functions []*NativeFunction) []*NativeFunction {
	registry, err := semantic.StandardLibraryRegistry()
	if err != nil {
		return functions
	}
	for _, function := range functions {
		if function == nil {
			continue
		}
		descriptor, ok := registry.Lookup(function.Name)
		if !ok || descriptor.Signature == nil {
			continue
		}
		signature := descriptor.Signature
		if signature.Kind != semantic.TypeFunction || len(signature.Parameters) != len(function.Parameters) {
			continue
		}
		if signature.Return == nil {
			continue
		}
		// Keep the legacy primitive return contract for runtime validation:
		// the semantic registry's table<T>/list<T> signatures are inference
		// descriptors, while implementations may legally narrow or reshape
		// their results (for example Table.SelectColumns).
		if function.ReturnType != nil {
			validationReturnType := semantic.CloneType(*function.ReturnType)
			function.validationReturnType = &validationReturnType
		}
		function.relaxGenericInference = true
		for index, parameter := range signature.Parameters {
			if function.Parameters[index].Type != nil {
				validationType := semantic.CloneType(*function.Parameters[index].Type)
				function.Parameters[index].validationType = &validationType
			}
			typeInfo := semantic.CloneType(parameter.Type)
			function.Parameters[index].Type = &typeInfo
			function.Parameters[index].Validate = nil
		}
		returnType := semantic.CloneType(*signature.Return)
		function.ReturnType = &returnType
	}
	return functions
}

func InstallStandardLibrary(environment *Environment) error {
	if environment == nil {
		return ErrNilEnvironment
	}
	modules, err := NewStandardLibrary()
	if err != nil {
		return err
	}
	for _, name := range StandardLibraryModuleNames() {
		module := modules[name]
		if err := environment.Define(name, module); err != nil {
			return err
		}
		fields, ok := module.Fields()
		if !ok {
			return fmt.Errorf("standard library module %q is not a record", name)
		}
		// The current lexer accepts dotted library names as one identifier in
		// invocation position. Install qualified aliases as well as module
		// records so both parsed forms resolve consistently.
		for _, field := range fields {
			if err := environment.Define(name+"."+field.Name, field.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// stdlibFunctionWithOptional marks any parameter positions as optional. This
// is used by M functions with more than one optional trailing argument.
func stdlibFunctionWithOptional(name string, parameters []string, optional []int, implementation ContextualNativeImplementation) *NativeFunction {
	fn := stdlibFunction(name, parameters, nil, implementation)
	for _, index := range optional {
		if index >= 0 && index < len(fn.Parameters) {
			fn.Parameters[index].Optional = true
		}
	}
	return fn
}

func typedNativeNames(function *NativeFunction, parameterNames []string, returnName string) *NativeFunction {
	if function == nil || len(function.Parameters) != len(parameterNames) {
		return function
	}
	parameterTypes := make([]semantic.Type, len(parameterNames))
	for index, name := range parameterNames {
		parameterTypes[index] = semanticTypeName(name)
	}
	return typedNative(function, parameterTypes, semanticTypeName(returnName))
}

func semanticTypeName(name string) semantic.Type {
	name = strings.TrimSpace(strings.ToLower(name))
	if strings.HasSuffix(name, "?") {
		inner := semanticTypeName(strings.TrimSpace(strings.TrimSuffix(name, "?")))
		if inner.Kind == semantic.TypeAny || inner.Kind == semantic.TypeUnknown {
			return inner
		}
		return semantic.NullableType(inner)
	}
	if strings.HasPrefix(name, "nullable ") {
		inner := semanticTypeName(strings.TrimSpace(strings.TrimPrefix(name, "nullable ")))
		if inner.Kind == semantic.TypeAny || inner.Kind == semantic.TypeUnknown {
			return inner
		}
		return semantic.NullableType(inner)
	}
	if name == "any" {
		return semantic.Type{Kind: semantic.TypeAny}
	}
	if name == "list" {
		return semantic.Type{Kind: semantic.TypeList, Item: runtimeSemanticTypePointer(semantic.UnknownType())}
	}
	if name == "table" {
		return semantic.Type{Kind: semantic.TypeTable}
	}
	if name == "record" {
		return semantic.Type{Kind: semantic.TypeRecord, Open: true}
	}
	if name == "function" {
		return semantic.Type{Kind: semantic.TypePrimitive, Name: "function"}
	}
	return semantic.Type{Kind: semantic.TypePrimitive, Name: name}
}

func typedNative(function *NativeFunction, parameterTypes []semantic.Type, returnType semantic.Type) *NativeFunction {
	if function == nil || len(function.Parameters) != len(parameterTypes) {
		return function
	}
	for index, typeInfo := range parameterTypes {
		copy := typeInfo
		function.Parameters[index].Type = &copy
		// Declarative types are authoritative; the legacy validators predate
		// nullable and structural signatures and would reject valid values.
		function.Parameters[index].Validate = nil
	}
	function.ReturnType = &returnType
	return function
}

func stdlibFunction(name string, parameters []string, validator func(Value) error, implementation ContextualNativeImplementation, optionalLast ...bool) *NativeFunction {
	descriptor := &NativeFunction{Name: name, Contextual: implementation}
	for index, parameter := range parameters {
		optional := len(optionalLast) > 0 && optionalLast[0] && index == len(parameters)-1
		descriptor.Parameters = append(descriptor.Parameters, NativeParameter{Name: parameter, Optional: optional, Validate: validator})
	}
	return descriptor
}

func numberUnary(value Value) error {
	if value.Kind() != KindNumber {
		return ErrTypeMismatch
	}
	return nil
}
func numberBinary(value Value) error {
	if value.Kind() != KindNumber {
		return ErrTypeMismatch
	}
	return nil
}
func logicalUnary(value Value) error {
	if value.Kind() != KindLogical {
		return ErrTypeMismatch
	}
	return nil
}
func textUnary(value Value) error {
	if value.Kind() != KindText {
		return ErrTypeMismatch
	}
	return nil
}
func textBinary(value Value) error {
	if value.Kind() != KindText {
		return ErrTypeMismatch
	}
	return nil
}
func listUnary(value Value) error {
	if value.Kind() != KindList {
		return ErrTypeMismatch
	}
	return nil
}
func tableUnary(value Value) error {
	if value.Kind() != KindTable {
		return ErrTypeMismatch
	}
	return nil
}

func textList(value Value, context *EvaluationContext) ([]string, error) {
	values, err := value.ListWithContext(context)
	if err != nil {
		return nil, err
	}
	result := make([]string, len(values))
	for i, item := range values {
		name, ok := item.Text()
		if !ok {
			return nil, fmt.Errorf("%w: expected text at list index %d", ErrTypeMismatch, i)
		}
		result[i] = name
	}
	return result, nil
}

func tableSortCriteria(value Value, context *EvaluationContext) ([]SortCriterion, error) {
	items, err := value.ListWithContext(context)
	if err != nil {
		return nil, err
	}
	criteria := make([]SortCriterion, len(items))
	for i, item := range items {
		if name, ok := item.Text(); ok {
			criteria[i] = SortCriterion{Column: name}
			continue
		}
		pair, pairErr := item.ListWithContext(context)
		if pairErr != nil || len(pair) != 2 {
			return nil, fmt.Errorf("Table.Sort criterion %d must be a column name or {name, order} pair", i)
		}
		name, nameOK := pair[0].Text()
		order, orderOK := pair[1].Number()
		if !nameOK || !orderOK {
			return nil, fmt.Errorf("Table.Sort criterion %d must contain text and numeric order", i)
		}
		switch order.RatString() {
		case "0":
			criteria[i] = SortCriterion{Column: name}
		case "1":
			criteria[i] = SortCriterion{Column: name, Descending: true}
		default:
			return nil, fmt.Errorf("Table.Sort criterion %d has unsupported order %s", i, order.RatString())
		}
	}
	return criteria, nil
}

func textListOrSingle(value Value, context *EvaluationContext) ([]string, error) {
	if name, ok := value.Text(); ok {
		return []string{name}, nil
	}
	return textList(value, context)
}

func textIndexArgument(value Value, label string) (int, error) {
	number, ok := value.Number()
	if !ok || !number.IsInt() || number.Sign() < 0 {
		return 0, fmt.Errorf("%w: %s must be a non-negative integer", ErrTypeMismatch, label)
	}
	if !number.Num().IsInt64() || number.Num().Int64() > int64(int(^uint(0)>>1)) {
		return 0, fmt.Errorf("%s is too large", label)
	}
	return int(number.Num().Int64()), nil
}

func textPad(source string, target int, pad string, atStart bool) (Value, error) {
	runes := []rune(source)
	if target <= len(runes) {
		return TextValue(source), nil
	}
	padRunes := []rune(pad)
	if len(padRunes) != 1 {
		return Value{}, fmt.Errorf("text padding character must contain exactly one Unicode code point")
	}
	missing := target - len(runes)
	padding := make([]rune, missing)
	for i := range padding {
		padding[i] = padRunes[0]
	}
	if atStart {
		return TextValue(string(append(padding, runes...))), nil
	}
	return TextValue(string(append(runes, padding...))), nil
}

// textDelimiterOccurrence decodes M's optional delimiter occurrence selector.
// A number is a zero-based occurrence from the start; {n, RelativePosition.FromEnd}
// selects the zero-based occurrence from the end.
func textDelimiterOccurrence(value Value, context *EvaluationContext) (int, bool, error) {
	if value.Kind() == KindNull {
		return 0, false, nil
	}
	if value.Kind() == KindNumber {
		index, err := textIndexArgument(value, "delimiter index")
		return index, false, err
	}
	items, err := value.ListWithContext(context)
	if err != nil {
		return 0, false, fmt.Errorf("delimiter index must be a number or {index, RelativePosition}")
	}
	if len(items) != 2 {
		return 0, false, fmt.Errorf("delimiter index list must contain index and RelativePosition")
	}
	index, err := textIndexArgument(items[0], "delimiter index")
	if err != nil {
		return 0, false, err
	}
	position, ok := items[1].Number()
	if !ok || !position.IsInt() || !position.Num().IsInt64() {
		return 0, false, fmt.Errorf("delimiter RelativePosition must be an integer")
	}
	switch position.Num().Int64() {
	case 0:
		return index, false, nil
	case 1:
		return index, true, nil
	default:
		return 0, false, fmt.Errorf("unsupported RelativePosition value %s", position.RatString())
	}
}

func locateTextDelimiter(text, delimiter string, occurrence int, fromEnd bool) (int, int, error) {
	if delimiter == "" {
		return 0, 0, fmt.Errorf("delimiter must not be empty")
	}
	if occurrence < 0 {
		return 0, 0, fmt.Errorf("delimiter occurrence must not be negative")
	}
	if !fromEnd {
		position := 0
		for i := 0; i <= occurrence; i++ {
			offset := strings.Index(text[position:], delimiter)
			if offset < 0 {
				return 0, 0, fmt.Errorf("delimiter occurrence %d was not found", occurrence)
			}
			position += offset
			if i != occurrence {
				position += len(delimiter)
			}
		}
		return position, position + len(delimiter), nil
	}
	position := len(text)
	for i := 0; i <= occurrence; i++ {
		offset := strings.LastIndex(text[:position], delimiter)
		if offset < 0 {
			return 0, 0, fmt.Errorf("delimiter occurrence %d from end was not found", occurrence)
		}
		position = offset
	}
	return position, position + len(delimiter), nil
}

func textDelimiterPart(args []Value, context *EvaluationContext, after bool) (Value, error) {
	text, ok := args[0].Text()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	delimiter, ok := args[1].Text()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	occurrence, fromEnd := 0, false
	if len(args) > 2 && args[2].Kind() != KindNull {
		var err error
		occurrence, fromEnd, err = textDelimiterOccurrence(args[2], context)
		if err != nil {
			return Value{}, err
		}
	}
	start, end, err := locateTextDelimiter(text, delimiter, occurrence, fromEnd)
	if err != nil {
		return Value{}, err
	}
	if after {
		return TextValue(text[end:]), nil
	}
	return TextValue(text[:start]), nil
}

func textBetweenDelimiters(args []Value, context *EvaluationContext) (Value, error) {
	text, ok := args[0].Text()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	startDelimiter, ok := args[1].Text()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	endDelimiter, ok := args[2].Text()
	if !ok {
		return Value{}, ErrTypeMismatch
	}
	startOccurrence, startFromEnd := 0, false
	endOccurrence, endFromEnd := 0, false
	if len(args) > 3 && args[3].Kind() != KindNull {
		var err error
		startOccurrence, startFromEnd, err = textDelimiterOccurrence(args[3], context)
		if err != nil {
			return Value{}, err
		}
	}
	if len(args) > 4 && args[4].Kind() != KindNull {
		var err error
		endOccurrence, endFromEnd, err = textDelimiterOccurrence(args[4], context)
		if err != nil {
			return Value{}, err
		}
	}
	_, contentStart, err := locateTextDelimiter(text, startDelimiter, startOccurrence, startFromEnd)
	if err != nil {
		return Value{}, err
	}
	endStart, _, err := locateTextDelimiter(text, endDelimiter, endOccurrence, endFromEnd)
	if err != nil {
		return Value{}, err
	}
	if endStart < contentStart {
		return Value{}, fmt.Errorf("end delimiter occurs before the selected start delimiter")
	}
	return TextValue(text[contentStart:endStart]), nil
}

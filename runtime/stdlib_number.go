package runtime

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

const maxNumberRoundDigits int64 = 10000

func numberPowerOfTen(exponent int64) (*big.Int, error) {
	if exponent < 0 || exponent > maxNumberRoundDigits {
		return nil, fmt.Errorf("number rounding digits exceed supported range")
	}
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(exponent), nil), nil
}

// numberFloor returns floor(value), including for negative non-integral values.
func numberFloor(value *big.Rat) *big.Int {
	q := new(big.Int)
	r := new(big.Int)
	q.QuoRem(value.Num(), value.Denom(), r)
	if value.Sign() < 0 && r.Sign() != 0 { q.Sub(q, big.NewInt(1)) }
	return q
}

func numberCeiling(value *big.Rat) *big.Int {
	q := new(big.Int)
	r := new(big.Int)
	q.QuoRem(value.Num(), value.Denom(), r)
	if value.Sign() > 0 && r.Sign() != 0 { q.Add(q, big.NewInt(1)) }
	return q
}

func numberScaleForDigits(value *big.Rat, digits int64) (*big.Rat, *big.Int, bool, error) {
	if digits > maxNumberRoundDigits || digits < -maxNumberRoundDigits {
		return nil, nil, false, fmt.Errorf("number rounding digits exceed supported range")
	}
	power, err := numberPowerOfTen(absInt64(digits))
	if err != nil { return nil, nil, false, err }
	if digits >= 0 {
		return new(big.Rat).Mul(value, new(big.Rat).SetInt(power)), power, true, nil
	}
	return new(big.Rat).Quo(value, new(big.Rat).SetInt(power)), power, false, nil
}

func absInt64(value int64) int64 {
	if value < 0 { return -value }
	return value
}

func numberUnscaleRounded(integer *big.Int, power *big.Int, multiply bool) *big.Rat {
	result := new(big.Rat).SetInt(integer)
	factor := new(big.Rat).SetInt(power)
	if multiply { return result.Quo(result, factor) }
	return result.Mul(result, factor)
}

func numberRoundExact(value *big.Rat, digits, mode int64, directed int) (*big.Rat, error) {
	scaled, power, multiply, err := numberScaleForDigits(value, digits)
	if err != nil { return nil, err }
	floor := numberFloor(scaled)
	if directed < 0 { return numberUnscaleRounded(floor, power, multiply), nil }
	if directed > 0 { return numberUnscaleRounded(numberCeiling(scaled), power, multiply), nil }

	if mode < 0 || mode > 4 { return nil, fmt.Errorf("Number.Round: unsupported rounding mode %d", mode) }
	fraction := new(big.Rat).Sub(scaled, new(big.Rat).SetInt(floor))
	cmp := new(big.Rat).Mul(fraction, big.NewRat(2, 1)).Cmp(big.NewRat(1, 1))
	rounded := new(big.Int).Set(floor)
	switch {
	case cmp < 0:
	case cmp > 0:
		rounded.Add(rounded, big.NewInt(1))
	default:
		switch mode {
		case 0: // RoundingMode.Up: toward positive infinity on ties.
			rounded.Add(rounded, big.NewInt(1))
		case 1: // RoundingMode.Down: toward negative infinity on ties.
		case 2: // RoundingMode.AwayFromZero.
			if scaled.Sign() >= 0 { rounded.Add(rounded, big.NewInt(1)) }
		case 3: // RoundingMode.TowardZero.
			if scaled.Sign() < 0 { rounded.Add(rounded, big.NewInt(1)) }
		case 4: // RoundingMode.ToEven.
			if new(big.Int).And(new(big.Int).Set(floor), big.NewInt(1)).Sign() != 0 {
				rounded.Add(rounded, big.NewInt(1))
			}
		}
	}
	return numberUnscaleRounded(rounded, power, multiply), nil
}

func numberDirectedRound(arguments []Value, direction int) (Value, error) {
	if arguments[0].Kind() == KindNull { return NullValue(), nil }
	value, ok := arguments[0].Number()
	if !ok { return Value{}, ErrTypeMismatch }
	digits := int64(0)
	if len(arguments) > 1 && arguments[1].Kind() != KindNull {
		n, ok := arguments[1].Number()
		if !ok || !n.IsInt() || !n.Num().IsInt64() { return Value{}, fmt.Errorf("rounding digits must be an integer in int64 range") }
		digits = n.Num().Int64()
	}
	result, err := numberRoundExact(value, digits, 4, direction)
	if err != nil { return Value{}, err }
	return NumberValue(result), nil
}


// numberToText formats the runtime's exact rational number using M's general
// format. Terminating decimals are emitted exactly; recurring rationals use
// a bounded significant-digit representation rather than an unbounded repeat.
func numberToText(value *big.Rat) string {
	if value == nil || value.Sign() == 0 {
		return "0"
	}
	denominator := new(big.Int).Set(value.Denom())
	two, five := int64(0), int64(0)
	rem := new(big.Int)
	for {
		rem.Mod(denominator, big.NewInt(2))
		if rem.Sign() != 0 { break }
		denominator.Quo(denominator, big.NewInt(2))
		two++
	}
	for {
		rem.Mod(denominator, big.NewInt(5))
		if rem.Sign() != 0 { break }
		denominator.Quo(denominator, big.NewInt(5))
		five++
	}
	if denominator.Cmp(big.NewInt(1)) == 0 {
		scale := two
		if five > scale { scale = five }
		numerator := new(big.Int).Set(value.Num())
		if two < scale { numerator.Mul(numerator, new(big.Int).Exp(big.NewInt(2), big.NewInt(scale-two), nil)) }
		if five < scale { numerator.Mul(numerator, new(big.Int).Exp(big.NewInt(5), big.NewInt(scale-five), nil)) }
		negative := numerator.Sign() < 0
		numerator.Abs(numerator)
		digits := numerator.String()
		if scale > 0 {
			for int64(len(digits)) <= scale { digits = "0" + digits }
			cut := int64(len(digits))-scale
			digits = digits[:cut] + "." + digits[cut:]
			digits = strings.TrimRight(strings.TrimRight(digits, "0"), ".")
		}
		if negative { return "-" + digits }
		return digits
	}
	return new(big.Float).SetPrec(128).SetRat(value).Text('g', 15)
}

// numberFormatFixed renders an exact rational with fixed fraction digits.
// It rounds midpoint ties to even before applying culture separators.
func numberFormatFixed(value *big.Rat, digits int64, grouping bool, decimalSeparator, groupingSeparator rune) (string, error) {
	rounded, err := numberRoundExact(value, digits, 4, 0)
	if err != nil { return "", err }
	power, err := numberPowerOfTen(digits)
	if err != nil { return "", err }
	scaled := new(big.Int).Mul(rounded.Num(), power)
	scaled.Quo(scaled, rounded.Denom())
	negative := scaled.Sign() < 0
	scaled.Abs(scaled)
	raw := scaled.String()
	if digits > 0 {
		for int64(len(raw)) <= digits { raw = "0" + raw }
		cut := int64(len(raw)) - digits
		raw = raw[:cut] + string(decimalSeparator) + raw[cut:]
	}
	integerEnd := len(raw)
	if digits > 0 { integerEnd = strings.LastIndex(raw, string(decimalSeparator)) }
	integerPart := raw[:integerEnd]
	if grouping {
		groups := make([]string, 0, (len(integerPart)+2)/3)
		for len(integerPart) > 3 {
			groups = append(groups, integerPart[len(integerPart)-3:])
			integerPart = integerPart[:len(integerPart)-3]
		}
		groups = append(groups, integerPart)
		for left, right := 0, len(groups)-1; left < right; left, right = left+1, right-1 {
			groups[left], groups[right] = groups[right], groups[left]
		}
		integerPart = strings.Join(groups, string(groupingSeparator))
	}
	if digits > 0 { raw = integerPart + raw[integerEnd:] } else { raw = integerPart }
	if negative { raw = "-" + raw }
	return raw, nil
}

func parseNumberStandardFormat(format string) (byte, int64, error) {
	if format == "" { return 'G', 0, nil }
	kind := byte(strings.ToUpper(format[:1])[0])
	if kind != 'G' && kind != 'F' && kind != 'N' {
		return 0, 0, fmt.Errorf("unsupported format %q; supported formats are G, F, and N", format)
	}
	if len(format) == 1 {
		if kind == 'F' || kind == 'N' { return kind, 2, nil }
		return kind, 0, nil
	}
	if kind == 'G' { return 0, 0, fmt.Errorf("general format precision is not supported") }
	for _, digit := range format[1:] {
		if digit < '0' || digit > '9' { return 0, 0, fmt.Errorf("invalid numeric format precision %q", format[1:]) }
	}
	precision, err := strconv.ParseInt(format[1:], 10, 32)
	if err != nil || precision > 99 { return 0, 0, fmt.Errorf("numeric format precision must be between 0 and 99") }
	return kind, precision, nil
}

func numberToTextValue(args []Value) (Value, error) {
	if args[0].Kind() == KindNull { return NullValue(), nil }
	number, ok := args[0].Number()
	if !ok { return Value{}, fmt.Errorf("Number.ToText: number: %w", ErrTypeMismatch) }
	format := "G"
	if len(args) > 1 && args[1].Kind() != KindNull {
		var formatOK bool
		format, formatOK = args[1].Text()
		if !formatOK { return Value{}, fmt.Errorf("Number.ToText: format must be text or null") }
	}
	culture := ""
	if len(args) > 2 && args[2].Kind() != KindNull {
		var cultureOK bool
		culture, cultureOK = args[2].Text()
		if !cultureOK { return Value{}, fmt.Errorf("Number.ToText: culture must be text or null") }
	}
	decimalSeparator, groupingSeparator, err := numberCultureSeparators(culture)
	if err != nil { return Value{}, fmt.Errorf("Number.ToText: %w", err) }
	kind, digits, err := parseNumberStandardFormat(format)
	if err != nil { return Value{}, fmt.Errorf("Number.ToText: %w", err) }
	if kind == 'G' {
		formatted := numberToText(number)
		if decimalSeparator != '.' {
			if index := strings.IndexByte(formatted, '.'); index >= 0 {
				formatted = formatted[:index] + string(decimalSeparator) + formatted[index+1:]
			}
		}
		return TextValue(formatted), nil
	}
	formatted, err := numberFormatFixed(number, digits, kind == 'N', decimalSeparator, groupingSeparator)
	if err != nil { return Value{}, fmt.Errorf("Number.ToText: %w", err) }
	return TextValue(formatted), nil
}


// numberFromTextValue parses the invariant numeric syntax supported by the
// exact rational value model. Culture is validated explicitly; localized
// grouping and decimal separators are not yet interpreted.
func numberFromTextValue(args []Value) (Value, error) {
	text, ok := args[0].Text()
	if !ok {
		return Value{}, fmt.Errorf("Number.FromText: text: %w", ErrTypeMismatch)
	}
	culture := ""
	if len(args) > 1 && args[1].Kind() != KindNull {
		var cultureOK bool
		culture, cultureOK = args[1].Text()
		if !cultureOK {
			return Value{}, fmt.Errorf("Number.FromText: culture must be text or null")
		}
	}
	decimalSeparator, groupingSeparator, err := numberCultureSeparators(culture)
	if err != nil {
		return Value{}, fmt.Errorf("Number.FromText: %w", err)
	}
	value, err := parseCultureNumber(text, decimalSeparator, groupingSeparator)
	if err != nil {
		return Value{}, fmt.Errorf("Number.FromText: %w", err)
	}
	return NumberValue(value), nil
}

// numberFromValue implements the scalar Number.From conversions supported by
// the current runtime value model. Null propagates, numbers are preserved,
// logical values map to 1/0, and text uses the exact invariant parser.
func numberFromValue(args []Value) (Value, error) {
	if len(args) > 1 && args[1].Kind() != KindNull {
		culture, ok := args[1].Text()
		if !ok {
			return Value{}, fmt.Errorf("Number.From: culture must be text or null")
		}
		if _, _, err := numberCultureSeparators(culture); err != nil {
			return Value{}, fmt.Errorf("Number.From: %w", err)
		}
	}
	switch args[0].Kind() {
	case KindNull:
		return NullValue(), nil
	case KindNumber:
		return args[0], nil
	case KindLogical:
		value, _ := args[0].Logical()
		if value { return NumberFromInt64(1), nil }
		return NumberFromInt64(0), nil
	case KindText:
		return numberFromTextValue(args)
	default:
		return Value{}, fmt.Errorf("Number.From: conversion from %v is not supported", args[0].Kind())
	}
}

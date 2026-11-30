package runtime

import (
	"fmt"
	"math/big"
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

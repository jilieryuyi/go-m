package runtime

import (
	"fmt"
	"math/big"
	"time"

	"github.com/jilieryuyi/go-m/token"
)

func durationNanoseconds(value Duration) (*big.Int, error) {
	seconds, ok := value.Seconds()
	if !ok { return nil, ErrTypeMismatch }
	nanos := new(big.Rat).Mul(seconds, new(big.Rat).SetInt64(1_000_000_000))
	if !nanos.IsInt() { return nil, fmt.Errorf("duration precision exceeds nanosecond resolution") }
	return new(big.Int).Set(nanos.Num()), nil
}

func temporalFromShift(value Temporal, delta Duration, sign int64) (Temporal, error) {
	if !value.IsValid() {
		return Temporal{}, fmt.Errorf("%w: temporal arithmetic requires a valid temporal value", ErrTypeMismatch)
	}
	nanos, err := durationNanoseconds(delta); if err != nil { return Temporal{}, err }
	if sign < 0 { nanos.Neg(nanos) }
	base, _ := value.Time()
	secondsPart, nanosPart := new(big.Int), new(big.Int)
	secondsPart.QuoRem(nanos, big.NewInt(1_000_000_000), nanosPart)
	if !secondsPart.IsInt64() { return Temporal{}, fmt.Errorf("duration is outside supported timestamp range") }
	absoluteSeconds := new(big.Int).Add(big.NewInt(base.Unix()), secondsPart)
	if !absoluteSeconds.IsInt64() { return Temporal{}, fmt.Errorf("duration is outside supported timestamp range") }
	shifted := time.Unix(absoluteSeconds.Int64(), int64(base.Nanosecond())+nanosPart.Int64()).In(base.Location())
	if shifted.Year() < 1 || shifted.Year() > 9999 { return Temporal{}, fmt.Errorf("resulting temporal year is outside 1..9999") }
	switch value.Kind() {
	case TemporalDate:
		if shifted.Hour() == 0 && shifted.Minute() == 0 && shifted.Second() == 0 && shifted.Nanosecond() == 0 {
			return NewDate(shifted.Year(), shifted.Month(), shifted.Day())
		}
		return NewDateTime(shifted)
	case TemporalDateTime:
		return NewDateTime(shifted)
	case TemporalDateTimeZone:
		return NewDateTimeZone(shifted)
	default:
		return Temporal{}, fmt.Errorf("%w: arithmetic is not defined for time-only values", ErrTypeMismatch)
	}
}

func temporalDifference(left, right Temporal) (Duration, error) {
	if !left.IsValid() || !right.IsValid() {
		return Duration{}, fmt.Errorf("%w: temporal subtraction requires valid temporal operands", ErrTypeMismatch)
	}
	if left.Kind() != right.Kind() { return Duration{}, fmt.Errorf("%w: cannot subtract temporal domains %d and %d", ErrTypeMismatch, left.Kind(), right.Kind()) }
	l, _ := left.Time(); r, _ := right.Time()
	if left.Kind() == TemporalDateTimeZone { l = l.UTC(); r = r.UTC() }
	seconds := new(big.Int).Sub(big.NewInt(l.Unix()), big.NewInt(r.Unix()))
	nanos := big.NewInt(int64(l.Nanosecond()-r.Nanosecond()))
	totalNanos := new(big.Int).Add(new(big.Int).Mul(seconds, big.NewInt(1_000_000_000)), nanos)
	return DurationFromSeconds(new(big.Rat).SetFrac(totalNanos, big.NewInt(1_000_000_000)))
}

func compareTemporalValues(left, right Value) (int, error) {
	l, lok := left.Temporal()
	r, rok := right.Temporal()
	if !lok || !rok {
		return 0, fmt.Errorf("%w: temporal comparison requires temporal operands", ErrTypeMismatch)
	}
	return compareTemporalScalars(l, r)
}

func evaluateTemporalArithmetic(operator token.Kind, left, right Value) (Value, error) {
	if operator == token.Plus || operator == token.Minus {
		if left.Kind() == KindDuration && right.Kind() == KindDuration {
			l, lok := left.Duration()
			r, rok := right.Duration()
			if !lok || !rok {
				return Value{}, fmt.Errorf("%w: duration arithmetic requires valid duration operands", ErrTypeMismatch)
			}
			ls, lsok := l.Seconds()
			rs, rsok := r.Seconds()
			if !lsok || !rsok {
				return Value{}, fmt.Errorf("%w: duration arithmetic requires valid duration values", ErrTypeMismatch)
			}
			if operator == token.Plus {
				ls.Add(ls, rs)
			} else {
				ls.Sub(ls, rs)
			}
			result, err := DurationFromSeconds(ls)
			if err != nil {
				return Value{}, err
			}
			return DurationValue(result)
		}
		if left.Kind() == KindTemporal && right.Kind() == KindDuration {
			temporal, _ := left.Temporal()
			duration, _ := right.Duration()
			if temporal.Kind() == TemporalTime {
				if operator == token.Minus {
					seconds, ok := duration.Seconds()
					if !ok { return Value{}, ErrTypeMismatch }
					var err error
					duration, err = DurationFromSeconds(new(big.Rat).Neg(seconds))
					if err != nil { return Value{}, err }
				}
				result, err := temporalTimeAdd(temporal, duration)
				if err != nil { return Value{}, err }
				return TemporalValue(result)
			}
			sign := int64(1)
			if operator == token.Minus { sign = -1 }
			result, err := temporalFromShift(temporal, duration, sign)
			if err != nil { return Value{}, err }
			return TemporalValue(result)
		}
		if operator == token.Plus && left.Kind() == KindDuration && right.Kind() == KindTemporal {
			return evaluateTemporalArithmetic(operator, right, left)
		}
		if operator == token.Minus && left.Kind() == KindTemporal && right.Kind() == KindTemporal {
			l, _ := left.Temporal(); r, _ := right.Temporal()
			difference, err := temporalDifference(l, r); if err != nil { return Value{}, err }; return DurationValue(difference)
		}
	}
	if operator == token.Star || operator == token.Slash {
		if left.Kind() == KindDuration && right.Kind() == KindNumber {
			duration, durationOK := left.Duration()
			seconds, secondsOK := duration.Seconds()
			number, numberOK := right.Number()
			if !durationOK || !secondsOK || !numberOK {
				return Value{}, fmt.Errorf("%w: duration scaling requires a valid duration and number", ErrTypeMismatch)
			}
			if operator == token.Slash {
				if number.Sign() == 0 {
					return Value{}, ErrDivisionByZero
				}
				seconds.Quo(seconds, number)
			} else {
				seconds.Mul(seconds, number)
			}
			result, err := DurationFromSeconds(seconds)
			if err != nil {
				return Value{}, err
			}
			return DurationValue(result)
		}
		if operator == token.Star && left.Kind() == KindNumber && right.Kind() == KindDuration {
			return evaluateTemporalArithmetic(operator, right, left)
		}
		if operator == token.Slash && left.Kind() == KindDuration && right.Kind() == KindDuration {
			l, lok := left.Duration()
			r, rok := right.Duration()
			if !lok || !rok {
				return Value{}, fmt.Errorf("%w: duration division requires valid duration operands", ErrTypeMismatch)
			}
			ls, lsok := l.Seconds()
			rs, rsok := r.Seconds()
			if !lsok || !rsok {
				return Value{}, fmt.Errorf("%w: duration division requires valid duration values", ErrTypeMismatch)
			}
			if rs.Sign() == 0 {
				return Value{}, ErrDivisionByZero
			}
			return NumberValue(new(big.Rat).Quo(ls, rs)), nil
		}
	}
	return Value{}, fmt.Errorf("%w: unsupported temporal arithmetic for kinds %d and %d", ErrTypeMismatch, left.Kind(), right.Kind())
}

// temporalTimeAdd applies a duration to a time-of-day value. M time values
// wrap within a 24-hour day; they never acquire a calendar date or zone.
func temporalTimeAdd(value Temporal, delta Duration) (Temporal, error) {
	if !value.IsValid() || value.Kind() != TemporalTime {
		return Temporal{}, fmt.Errorf("%w: Time.Add requires a time value", ErrTypeMismatch)
	}
	deltaNanos, err := durationNanoseconds(delta)
	if err != nil {
		return Temporal{}, err
	}
	base, _ := value.Time()
	dayNanos := big.NewInt(86_400_000_000_000)
	currentNanos := big.NewInt(int64(base.Hour())*3_600_000_000_000 +
		int64(base.Minute())*60_000_000_000 +
		int64(base.Second())*1_000_000_000 +
		int64(base.Nanosecond()))
	total := new(big.Int).Add(currentNanos, deltaNanos)
	total.Mod(total, dayNanos)
	if total.Sign() < 0 {
		total.Add(total, dayNanos)
	}
	n := total.Int64()
	hour := int(n / 3_600_000_000_000)
	n %= 3_600_000_000_000
	minute := int(n / 60_000_000_000)
	n %= 60_000_000_000
	second := int(n / 1_000_000_000)
	nanosecond := int(n % 1_000_000_000)
	return NewTime(hour, minute, second, nanosecond)
}

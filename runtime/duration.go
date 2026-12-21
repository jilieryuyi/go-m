package runtime

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Duration stores an exact signed number of seconds. It is deliberately
// independent of Number and Temporal: a duration is a time span, not a scalar
// measurement or a calendar timestamp.
type Duration struct { seconds *big.Rat }

func NewDuration(days, hours, minutes, seconds *big.Rat) (Duration, error) {
	values := []*big.Rat{days, hours, minutes, seconds}
	factors := []int64{86400, 3600, 60, 1}
	total := new(big.Rat)
	for i, value := range values {
		if value == nil { continue }
		term := new(big.Rat).Mul(value, new(big.Rat).SetInt64(factors[i]))
		total.Add(total, term)
	}
	return Duration{seconds: total}, nil
}

func DurationFromSeconds(seconds *big.Rat) (Duration, error) {
	if seconds == nil { return Duration{}, fmt.Errorf("duration seconds must not be nil") }
	return Duration{seconds:new(big.Rat).Set(seconds)}, nil
}

func (d Duration) IsValid() bool { return d.seconds != nil }
func (d Duration) Seconds() (*big.Rat, bool) {
	if d.seconds == nil { return nil, false }
	return new(big.Rat).Set(d.seconds), true
}

// ParseDurationText accepts the invariant M-style [-]d.hh:mm:ss[.fraction]
// representation. Fractional seconds are retained exactly as a rational.
func ParseDurationText(input string) (Duration, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return Duration{}, fmt.Errorf("empty duration text")
	}
	negative := false
	if input[0] == '-' || input[0] == '+' {
		negative = input[0] == '-'
		input = input[1:]
	}
	dot := strings.IndexByte(input, '.')
	// The day component is everything before the first dot, so it can never
	// contain a second dot; fractional seconds after "ss" legitimately do.
	if dot < 1 {
		return Duration{}, fmt.Errorf("duration must use d.hh:mm:ss[.fraction] format")
	}
	days, err := strconv.ParseUint(input[:dot], 10, 64)
	if err != nil {
		return Duration{}, fmt.Errorf("invalid duration day component")
	}
	clock := strings.Split(input[dot+1:], ":")
	if len(clock) != 3 {
		return Duration{}, fmt.Errorf("duration clock must use hh:mm:ss")
	}
	hours, e1 := strconv.ParseUint(clock[0], 10, 8)
	minutes, e2 := strconv.ParseUint(clock[1], 10, 8)
	secondsText := clock[2]
	if e1 != nil || e2 != nil || hours > 23 || minutes > 59 || secondsText == "" {
		return Duration{}, fmt.Errorf("invalid duration clock component")
	}
	// Accept decimal seconds only. big.Rat.SetString also accepts fractions
	// such as "1/3", which are useful internally but are not M duration text.
	parts := strings.Split(secondsText, ".")
	if len(parts) > 2 || parts[0] == "" {
		return Duration{}, fmt.Errorf("invalid duration seconds component")
	}
	for _, part := range parts {
		if part == "" && len(parts) == 2 {
			return Duration{}, fmt.Errorf("invalid duration fractional seconds")
		}
		for _, ch := range part {
			if ch < '0' || ch > '9' {
				return Duration{}, fmt.Errorf("invalid duration seconds component")
			}
		}
	}
	seconds, ok := new(big.Rat).SetString(secondsText)
	if !ok || seconds.Cmp(big.NewRat(60, 1)) >= 0 {
		return Duration{}, fmt.Errorf("invalid duration seconds component")
	}
	whole := new(big.Int).SetUint64(days)
	whole.Mul(whole, big.NewInt(86400))
	whole.Add(whole, new(big.Int).SetUint64(hours*3600+minutes*60))
	total := new(big.Rat).Add(new(big.Rat).SetInt(whole), seconds)
	if negative {
		total.Neg(total)
	}
	return Duration{seconds: total}, nil
}

func (d Duration) String() string {
	if !d.IsValid() { return "<invalid-duration>" }
	value := new(big.Rat).Set(d.seconds)
	negative := value.Sign() < 0
	value.Abs(value)
	whole := new(big.Int).Quo(value.Num(), value.Denom())
	remainder := new(big.Rat).Sub(value, new(big.Rat).SetInt(whole))
	secondsPerDay := big.NewInt(86400)
	days := new(big.Int).Quo(whole, secondsPerDay)
	rest := new(big.Int).Mod(whole, secondsPerDay)
	hours := new(big.Int).Quo(rest, big.NewInt(3600))
	rest.Mod(rest, big.NewInt(3600))
	minutes := new(big.Int).Quo(rest, big.NewInt(60))
	seconds := new(big.Int).Mod(rest, big.NewInt(60))
	result := fmt.Sprintf("%s%s.%02d:%02d:%02d", map[bool]string{true:"-",false:""}[negative], days.String(), hours.Int64(), minutes.Int64(), seconds.Int64())
	if remainder.Sign() != 0 {
		// Text output is a decimal diagnostic representation. The value and
		// HostValue codec retain the exact rational independently of this format.
		// Render at most 18 fractional digits by truncating the exact
		// rational. FloatString rounds, which can carry into the next whole
		// second (for example 0.9999999999999999999), producing a string that
		// no longer describes the stored duration.
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
		scaled := new(big.Int).Mul(remainder.Num(), scale)
		fraction := new(big.Int).Quo(scaled, remainder.Denom())
		digits := fraction.String()
		decimal := strings.TrimRight(strings.Repeat("0", 18-len(digits))+digits, "0")
		if decimal != "" {
			result += "." + decimal
		}
	}
	return result
}

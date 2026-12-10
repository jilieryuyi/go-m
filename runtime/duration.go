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
	if input == "" { return Duration{}, fmt.Errorf("empty duration text") }
	negative := strings.HasPrefix(input, "-")
	unsigned := strings.TrimPrefix(strings.TrimPrefix(input, "-"), "+")
	dot := strings.IndexByte(unsigned, '.')
	if dot < 1 { return Duration{}, fmt.Errorf("duration must use d.hh:mm:ss format") }
	days, err := strconv.ParseInt(unsigned[:dot], 10, 64)
	if err != nil || days < 0 { return Duration{}, fmt.Errorf("invalid duration day component") }
	clock := strings.Split(unsigned[dot+1:], ":")
	if len(clock) != 3 { return Duration{}, fmt.Errorf("duration clock must use hh:mm:ss") }
	hours, e1 := strconv.ParseInt(clock[0],10,64)
	minutes, e2 := strconv.ParseInt(clock[1],10,64)
	seconds, ok := new(big.Rat).SetString(clock[2])
	if e1 != nil || e2 != nil || !ok || hours < 0 || hours > 23 || minutes < 0 || minutes > 59 || seconds.Sign() < 0 || seconds.Cmp(big.NewRat(60,1)) >= 0 {
		return Duration{}, fmt.Errorf("invalid duration clock component")
	}
	whole := new(big.Int).Mul(big.NewInt(days), big.NewInt(86400))
	whole.Add(whole, big.NewInt(hours*3600+minutes*60))
	total := new(big.Rat).SetInt(whole)
	total.Add(total, seconds)
	if negative { total.Neg(total) }
	return Duration{seconds:total}, nil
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
		// The diagnostic formatter emits up to 18 fractional decimal digits for
		// repeating rationals. The host codec stores the exact rational directly.
		scaled := new(big.Rat).Mul(remainder, new(big.Rat).SetInt64(1_000_000_000))
		if !scaled.IsInt() { return result + "." + remainder.FloatString(18) }
		fraction := fmt.Sprintf("%09d", scaled.Num().Int64())
		result += "." + strings.TrimRight(fraction, "0")
	}
	return result
}

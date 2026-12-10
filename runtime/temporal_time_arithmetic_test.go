package runtime

import (
	"math/big"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/token"
)

func TestTimeBinaryArithmeticWrapsAtMidnight(t *testing.T) {
	base, err := NewTime(23, 59, 59, 750_000_000)
	if err != nil { t.Fatal(err) }
	value := temporalValueForArithmeticTest(t, base)
	cases := []struct {
		name string
		operator token.Kind
		seconds *big.Rat
		want string
	}{
		{name: "add across midnight", operator: token.Plus, seconds: big.NewRat(1, 2), want: "00:00:00.25"},
		{name: "subtract across midnight", operator: token.Minus, seconds: big.NewRat(1, 1), want: "23:59:58.75"},
		{name: "add negative duration", operator: token.Plus, seconds: big.NewRat(-2, 1), want: "23:59:57.75"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			delta := durationValueForArithmeticTest(t, test.seconds)
			got, err := evaluateArithmetic(test.operator, value, delta)
			if err != nil { t.Fatal(err) }
			temporal, ok := got.Temporal()
			if !ok || temporal.Kind() != TemporalTime || temporal.String() != test.want {
				t.Fatalf("got %v (%s), want Time %s", got, temporal.String(), test.want)
			}
		})
	}
}

func TestTimeBinaryArithmeticPreservesNanosecondPrecision(t *testing.T) {
	base, err := NewTime(12, 0, 0, 1)
	if err != nil { t.Fatal(err) }
	value := temporalValueForArithmeticTest(t, base)
	delta := durationValueForArithmeticTest(t, big.NewRat(1, 1_000_000_000))
	got, err := evaluateArithmetic(token.Plus, value, delta)
	if err != nil { t.Fatal(err) }
	result, ok := got.Temporal()
	if !ok || result.String() != "12:00:00.000000002" {
		t.Fatalf("adding one nanosecond yielded %v", got)
	}
}

func TestTimeArithmeticDoesNotChangeTemporalDomain(t *testing.T) {
	base, err := NewTime(0, 0, 0, 0)
	if err != nil { t.Fatal(err) }
	value := temporalValueForArithmeticTest(t, base)
	delta := durationValueForArithmeticTest(t, new(big.Rat).SetInt64(86_400))
	got, err := evaluateArithmetic(token.Plus, value, delta)
	if err != nil { t.Fatal(err) }
	result, ok := got.Temporal()
	if !ok || result.Kind() != TemporalTime || result.String() != base.String() {
		t.Fatalf("adding one day changed Time domain/value: %v", got)
	}
	_ = time.UTC
}

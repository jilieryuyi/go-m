package runtime

import (
	"errors"
	"math/big"
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestTemporalArithmeticRejectsInvalidDurationOperands(t *testing.T) {
	validDuration, err := DurationFromSeconds(new(big.Rat).SetInt64(2))
	if err != nil { t.Fatal(err) }
	valid, err := DurationValue(validDuration)
	if err != nil { t.Fatal(err) }
	invalid := Value{kind: KindDuration}
	number := NumberFromInt64(2)
	tests := []struct { name string; op token.Kind; left, right Value }{
		{"add invalid left", token.Plus, invalid, valid},
		{"add invalid right", token.Plus, valid, invalid},
		{"subtract invalid left", token.Minus, invalid, valid},
		{"subtract invalid right", token.Minus, valid, invalid},
		{"multiply invalid duration", token.Star, invalid, number},
		{"multiply invalid duration on right", token.Star, number, invalid},
		{"divide invalid duration by number", token.Slash, invalid, number},
		{"divide invalid duration by duration", token.Slash, invalid, valid},
		{"divide by invalid duration", token.Slash, valid, invalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := evaluateTemporalArithmetic(test.op, test.left, test.right)
			if !errors.Is(err, ErrTypeMismatch) { t.Fatalf("error = %v, want ErrTypeMismatch", err) }
		})
	}
}

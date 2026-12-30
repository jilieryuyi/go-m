package runtime

import (
	"math/big"
	"testing"
)

func TestDurationStringUsesExactDecimalDigitsWhenFinite(t *testing.T) {
	value, err := DurationFromSeconds(big.NewRat(1, 8))
	if err != nil { t.Fatal(err) }
	if got, want := value.String(), "0.00:00:00.125"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	parsed, err := ParseDurationText(value.String())
	if err != nil { t.Fatal(err) }
	gotSeconds, _ := parsed.Seconds()
	wantSeconds, _ := value.Seconds()
	if gotSeconds.Cmp(wantSeconds) != 0 {
		t.Fatalf("parse(format(value)) = %s, want %s", gotSeconds, wantSeconds)
	}
}

func TestDurationStringTruncatesRepeatingRationalWithoutCarry(t *testing.T) {
	repeating := new(big.Rat).SetFrac(
		new(big.Int).SetUint64(9_999_999_999_999_999_999),
		new(big.Int).SetUint64(10_000_000_000_000_000_000),
	)
	value, err := DurationFromSeconds(repeating)
	if err != nil { t.Fatal(err) }
	if got, want := value.String(), "0.00:00:00.999999999999999999"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestDurationStringTruncatesRepeatingFractionDeterministically(t *testing.T) {
	value, err := DurationFromSeconds(big.NewRat(1, 3))
	if err != nil { t.Fatal(err) }
	if got, want := value.String(), "0.00:00:00.333333333333333333"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestDurationStringPreservesNegativeSubsecondSign(t *testing.T) {
	value, err := DurationFromSeconds(big.NewRat(-1, 8))
	if err != nil { t.Fatal(err) }
	if got, want := value.String(), "-0.00:00:00.125"; got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

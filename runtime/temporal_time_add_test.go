package runtime

import (
	"math/big"
	"testing"
)

func TestTemporalTimeAddWrapsWithinDay(t *testing.T) {
	clock, err := ParseTimeText("23:59:59.750")
	if err != nil { t.Fatal(err) }
	delta, err := ParseDurationText("0.00:00:01.500")
	if err != nil { t.Fatal(err) }
	got, err := temporalTimeAdd(clock, delta)
	if err != nil { t.Fatal(err) }
	if want := "00:00:01.250"; got.String() != want {
		t.Fatalf("positive wrap = %s, want %s", got, want)
	}

	negative, err := ParseDurationText("-0.00:00:02.500")
	if err != nil { t.Fatal(err) }
	got, err = temporalTimeAdd(clock, negative)
	if err != nil { t.Fatal(err) }
	if want := "23:59:57.250"; got.String() != want {
		t.Fatalf("negative wrap = %s, want %s", got, want)
	}
}

func TestTemporalTimeAddHandlesMultiDayDurationsExactly(t *testing.T) {
	clock, err := ParseTimeText("12:00:00.000000001")
	if err != nil { t.Fatal(err) }
	delta, err := DurationFromSeconds(newRatSeconds("172800.000000002"))
	if err != nil { t.Fatal(err) }
	got, err := temporalTimeAdd(clock, delta)
	if err != nil { t.Fatal(err) }
	if want := "12:00:00.000000003"; got.String() != want {
		t.Fatalf("multi-day addition = %s, want %s", got, want)
	}
}

func TestTimeAddStandardLibraryRegistrationAndValidation(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, ok := library["Time"]
	if !ok { t.Fatal("missing Time module") }
	functionValue, ok := module.Field("Add")
	if !ok { t.Fatal("missing Time.Add") }
	callable, ok := functionValue.Function()
	if !ok { t.Fatal("Time.Add is not callable") }

	clock, _ := ParseTimeText("23:59:59")
	delta, _ := ParseDurationText("0.00:00:02")
	result := callable.Call([]Value{mustTemporalValue(t, clock), mustDurationValue(t, delta)})
	if result.Kind() == KindError { t.Fatalf("Time.Add returned %s", result) }
	got, ok := result.Temporal()
	if !ok || got.String() != "00:00:01" { t.Fatalf("Time.Add result = %s", result) }

	badClock := TextValue("23:59:59")
	if result := callable.Call([]Value{badClock, mustDurationValue(t, delta)}); result.Kind() != KindError {
		t.Fatalf("Time.Add accepted non-time input: %s", result)
	}
	if result := callable.Call([]Value{mustTemporalValue(t, clock), NumberFromInt64(1)}); result.Kind() != KindError {
		t.Fatalf("Time.Add accepted non-duration input: %s", result)
	}
}

func TestTemporalTimeAddRejectsSubNanosecondDuration(t *testing.T) {
	clock, _ := ParseTimeText("00:00:00")
	delta, err := DurationFromSeconds(newRatSeconds("0.0000000001"))
	if err != nil { t.Fatal(err) }
	if _, err := temporalTimeAdd(clock, delta); err == nil {
		t.Fatal("accepted duration finer than runtime nanosecond resolution")
	}
}

func mustTemporalValue(t *testing.T, value Temporal) Value {
	t.Helper()
	result, err := TemporalValue(value)
	if err != nil { t.Fatal(err) }
	return result
}

func mustDurationValue(t *testing.T, value Duration) Value {
	t.Helper()
	result, err := DurationValue(value)
	if err != nil { t.Fatal(err) }
	return result
}

func newRatSeconds(value string) *big.Rat {
	result, ok := new(big.Rat).SetString(value)
	if !ok { panic("invalid rational test value") }
	return result
}

func TestTimeFromNumericDayFraction(t *testing.T) {
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, ok := library["Time"]
	if !ok { t.Fatal("missing Time module") }
	value, ok := module.Field("From")
	if !ok { t.Fatal("missing Time.From") }
	callable, ok := value.Function()
	if !ok { t.Fatal("Time.From is not callable") }

	for _, test := range []struct{ serial *big.Rat; want string }{
		{big.NewRat(1, 2), "12:00:00"},
		{big.NewRat(1, 4), "06:00:00"},
		{big.NewRat(-1, 4), "18:00:00"},
		{big.NewRat(5, 4), "06:00:00"},
	} {
		result := callable.Call([]Value{NumberValue(test.serial)})
		got, ok := result.Temporal()
		if !ok || got.String() != test.want {
			t.Errorf("Time.From(%s) = %s, want %s", test.serial, result, test.want)
		}
	}
	if result := callable.Call([]Value{NumberValue(newRatSeconds("0.00000000000001"))}); result.Kind() != KindError {
		t.Fatalf("Time.From accepted sub-nanosecond serial: %s", result)
	}
}

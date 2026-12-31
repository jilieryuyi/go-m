package runtime

import (
	"math/big"
	"testing"
)

func callTemporalConstructor(t *testing.T, moduleName, functionName string, argument Value) Value {
	t.Helper()
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, ok := library[moduleName]
	if !ok { t.Fatalf("missing module %s", moduleName) }
	functionValue, ok := module.Field(functionName)
	if !ok { t.Fatalf("missing %s.%s", moduleName, functionName) }
	callable, ok := functionValue.Function()
	if !ok { t.Fatalf("%s.%s is not callable", moduleName, functionName) }
	return callable.Call([]Value{argument})
}

func TestDateFromNumericSerialUsesMBaseDate(t *testing.T) {
	tests := []struct{ serial *big.Rat; want string }{
		{big.NewRat(0, 1), "1899-12-30"},
		{big.NewRat(2, 1), "1900-01-01"},
		{big.NewRat(-1, 1), "1899-12-29"},
		{big.NewRat(1, 2), "1899-12-30"},
	}
	for _, test := range tests {
		result := callTemporalConstructor(t, "Date", "From", NumberValue(test.serial))
		got, ok := result.Temporal()
		if !ok || got.Kind() != TemporalDate || got.String() != test.want {
			t.Errorf("Date.From(%s) = %s, want %s", test.serial, result, test.want)
		}
	}
}

func TestDateTimeFromNumericSerialPreservesDayFraction(t *testing.T) {
	tests := []struct{ serial *big.Rat; want string }{
		{big.NewRat(0, 1), "1899-12-30T00:00:00"},
		{big.NewRat(1, 2), "1899-12-30T12:00:00"},
		{big.NewRat(3, 2), "1899-12-31T12:00:00"},
		{big.NewRat(-1, 4), "1899-12-29T18:00:00"},
	}
	for _, test := range tests {
		result := callTemporalConstructor(t, "DateTime", "From", NumberValue(test.serial))
		got, ok := result.Temporal()
		if !ok || got.Kind() != TemporalDateTime || got.String() != test.want {
			t.Errorf("DateTime.From(%s) = %s, want %s", test.serial, result, test.want)
		}
	}
}

func TestDateTimeFromNumericSerialRejectsSubNanosecondAndOutOfRange(t *testing.T) {
	for _, serial := range []*big.Rat{
		big.NewRat(1, 86_400_000_000_000_000),
		big.NewRat(3_000_000, 1),
		big.NewRat(-700_000, 1),
	} {
		result := callTemporalConstructor(t, "DateTime", "From", NumberValue(serial))
		if result.Kind() != KindError {
			t.Errorf("DateTime.From(%s) unexpectedly returned %s", serial, result)
		}
	}
}

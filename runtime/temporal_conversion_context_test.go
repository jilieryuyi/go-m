package runtime

import (
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/semantic"
)

func transformOneTemporalValue(t *testing.T, input Value, target string, context TemporalConversionContext) Temporal {
	t.Helper()
	table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: input}),
	})
	if err != nil { t.Fatal(err) }
	converted, err := table.TransformColumnTypesWithCultureAndTemporalContextLazyWithContext(
		NewEvaluationContext(),
		[]TableColumnTypeTransform{{Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: target}}},
		"",
		context,
	)
	if err != nil { t.Fatal(err) }
	result, err := converted.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	value, found, err := result.rows[0].FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("converted field found=%t err=%v", found, err) }
	valueTemporal, ok := value.Temporal()
	if !ok { t.Fatalf("converted value kind = %v", value.Kind()) }
	return valueTemporal
}

func TestTemporalConversionContextControlsDateTimeZoneOffset(t *testing.T) {
	location := time.FixedZone("UTC+08", 8*60*60)
	context := NewTemporalConversionContext(location)
	cases := []struct {
		name string
		input Temporal
		want string
	}{
		{
			name: "date",
			input: mustTemporal(t)(NewDate(2024, time.January, 2)),
			want: "2024-01-02T00:00:00+08:00",
		},
		{
			name: "time uses M epoch date",
			input: mustTemporal(t)(NewTime(3, 4, 5, 123000000)),
			want: "1899-12-30T03:04:05.123+08:00",
		},
		{
			name: "datetime",
			input: mustTemporal(t)(NewDateTime(time.Date(2024, time.January, 2, 3, 4, 5, 123000000, time.UTC))),
			want: "2024-01-02T03:04:05.123+08:00",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := transformOneTemporalValue(t, mustTemporalValue(t, test.input), "datetimezone", context)
			if got.String() != test.want { t.Fatalf("datetimezone = %s, want %s", got, test.want) }
			actual, _ := got.Time()
			_, offset := actual.Zone()
			if offset != 8*60*60 { t.Fatalf("offset = %d, want +08:00", offset) }
		})
	}
}

func TestTemporalConversionContextConvertsDateTimeZoneToLocalWallClock(t *testing.T) {
	input, err := ParseDateTimeZoneText("2024-01-01T00:30:00+08:00")
	if err != nil { t.Fatal(err) }
	utc := transformOneTemporalValue(t, mustTemporalValue(t, input), "datetime", DefaultTemporalConversionContext())
	utcTime, _ := utc.Time()
	if got := utcTime.Format("2006-01-02T15:04:05"); got != "2023-12-31T16:30:00" {
		t.Fatalf("UTC wall clock = %s", got)
	}
	location := time.FixedZone("UTC-08", -8*60*60)
	local := transformOneTemporalValue(t, mustTemporalValue(t, input), "datetime", NewTemporalConversionContext(location))
	localTime, _ := local.Time()
	if got := localTime.Format("2006-01-02T15:04:05"); got != "2023-12-31T08:30:00" {
		t.Fatalf("local wall clock = %s", got)
	}
}

func TestTemporalConversionContextDefaultsToUTC(t *testing.T) {
	input, err := NewDate(2024, time.January, 2)
	if err != nil { t.Fatal(err) }
	got := transformOneTemporalValue(t, mustTemporalValue(t, input), "datetimezone", TemporalConversionContext{})
	value, _ := got.Time()
	_, offset := value.Zone()
	if offset != 0 { t.Fatalf("zero-value context offset = %d, want UTC", offset) }
}


func TestTableTransformColumnTypesUsesCultureAndTemporalContextForTextZone(t *testing.T) {
	location := time.FixedZone("UTC+05:30", 5*60*60+30*60)
	context := NewTemporalConversionContext(location)
	table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("29.02.2024 12:34:56")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	converted, err := table.TransformColumnTypesWithCultureAndTemporalContextLazy(
		[]TableColumnTypeTransform{{Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "datetimezone"}}},
		"de-DE",
		context,
	)
	if err != nil {
		t.Fatal(err)
	}
	result, err := converted.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := result.rows[0].FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("converted field found=%t err=%v", found, err)
	}
	got, ok := value.Temporal()
	if !ok {
		t.Fatalf("converted kind = %v", value.Kind())
	}
	if want := "2024-02-29T12:34:56+05:30"; got.String() != want {
		t.Fatalf("localized table datetimezone = %s, want %s", got, want)
	}
}


// DateTimeZone conversion must not inherit time.Date's implicit choice for
// nonexistent or repeated wall-clock times around daylight-saving changes.
func TestTableTransformColumnTypesRejectsDSTGapAndOverlap(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("IANA timezone database unavailable: %v", err)
	}
	cases := []struct {
		name, wallClock, diagnostic string
	}{
		{name: "spring forward gap", wallClock: "2024-03-10T02:30:00", diagnostic: "DST gap"},
		{name: "fall back overlap", wallClock: "2024-11-03T01:30:00", diagnostic: "DST overlap"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input, err := ParseDateTimeText(test.wallClock, "invariant")
			if err != nil { t.Fatal(err) }
			table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
				mustRecord(t, RecordField{Name: "value", Value: mustTemporalValueForConversionTest(t, input)}),
			})
			if err != nil { t.Fatal(err) }
			converted, err := table.TransformColumnTypesWithCultureAndTemporalContextLazy(
				[]TableColumnTypeTransform{{Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "datetimezone"}}},
				"",
				NewTemporalConversionContext(location),
			)
			if err != nil { t.Fatal(err) }
			_, err = converted.Materialize(NewEvaluationContext(), 0)
			if err == nil || !strings.Contains(err.Error(), test.diagnostic) {
				t.Fatalf("conversion error = %v, want diagnostic containing %q", err, test.diagnostic)
			}
		})
	}
}

func mustTemporalValueForConversionTest(t *testing.T, value Temporal) Value {
	t.Helper()
	result, err := TemporalValue(value)
	if err != nil { t.Fatal(err) }
	return result
}


// Converting an already-zoned value to DateTimeZone is an identity operation:
// the host's local-zone policy must not reinterpret its wall clock or replace
// its explicit offset.
func TestTableTransformColumnTypesPreservesExistingDateTimeZone(t *testing.T) {
	cases := []struct {
		name, input, want string
	}{
		{name: "positive offset crossing UTC date", input: "2024-01-01T00:30:00+14:00", want: "2024-01-01T00:30:00+14:00"},
		{name: "negative offset crossing UTC date", input: "2024-01-01T23:30:00-12:00", want: "2024-01-01T23:30:00-12:00"},
		{name: "fractional seconds and half-hour offset", input: "2024-06-01T12:34:56.123456789+05:30", want: "2024-06-01T12:34:56.123456789+05:30"},
	}
	hostLocation, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("IANA timezone database unavailable: %v", err)
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input, err := ParseDateTimeZoneText(test.input)
			if err != nil { t.Fatal(err) }
			got := transformOneTemporalValue(t, mustTemporalValue(t, input), "datetimezone", NewTemporalConversionContext(hostLocation))
			if got.String() != test.want {
				t.Fatalf("DateTimeZone conversion = %s, want unchanged explicit-offset value %s", got, test.want)
			}
			before, _ := input.Time()
			after, _ := got.Time()
			if !before.Equal(after) {
				t.Fatalf("instant changed: before=%s after=%s", before.UTC(), after.UTC())
			}
		})
	}
}

func TestDateTimeZoneToLocalFreezesContextOffset(t *testing.T) {
	input, err := ParseDateTimeZoneText("2024-07-01T12:00:00+00:00")
	if err != nil { t.Fatal(err) }
	location, err := time.LoadLocation("America/New_York")
	if err != nil { t.Skipf("IANA timezone database unavailable: %v", err) }
	got, err := DateTimeZoneToLocal(input, NewTemporalConversionContext(location))
	if err != nil { t.Fatal(err) }
	if want := "2024-07-01T08:00:00-04:00"; got.String() != want {
		t.Fatalf("DateTimeZone.ToLocal = %s, want %s", got, want)
	}
	if got.Kind() != TemporalDateTimeZone { t.Fatalf("kind = %v, want DateTimeZone", got.Kind()) }
}

// DateTimeZone values are converted through the injected local-zone policy
// when the target drops the explicit offset. These cases cross the UTC date
// boundary so accidentally using the source wall clock is observable.
func TestTemporalConversionContextDropsDateTimeZoneUsingLocalCalendar(t *testing.T) {
	input, err := ParseDateTimeZoneText("2024-01-01T00:30:00+08:00")
	if err != nil { t.Fatal(err) }
	context := NewTemporalConversionContext(time.FixedZone("UTC-08", -8*60*60))

	date := transformOneTemporalValue(t, mustTemporalValue(t, input), "date", context)
	if date.Kind() != TemporalDate || date.String() != "2023-12-31" {
		t.Fatalf("DateTimeZone to date = %s (kind %v), want local date 2023-12-31", date, date.Kind())
	}

	clock := transformOneTemporalValue(t, mustTemporalValue(t, input), "time", context)
	if clock.Kind() != TemporalTime || clock.String() != "08:30:00" {
		t.Fatalf("DateTimeZone to time = %s (kind %v), want local time 08:30:00", clock, clock.Kind())
	}
}

// Changing the host conversion context must affect only conversions that
// intentionally remove or attach a zone. The original scalar remains an
// immutable explicit-offset value and can be converted repeatedly.
func TestTemporalConversionContextDoesNotMutateDateTimeZoneSource(t *testing.T) {
	input, err := ParseDateTimeZoneText("2024-06-01T00:15:00+05:45")
	if err != nil { t.Fatal(err) }
	before := input.String()

	locations := []struct {
		name string
		zone *time.Location
		want string
	}{
		{name: "UTC", zone: time.UTC, want: "2024-05-31T18:30:00"},
		{name: "UTC minus twelve", zone: time.FixedZone("UTC-12", -12*60*60), want: "2024-05-31T06:30:00"},
		{name: "UTC plus fourteen", zone: time.FixedZone("UTC+14", 14*60*60), want: "2024-06-01T08:30:00"},
	}
	for _, test := range locations {
		t.Run(test.name, func(t *testing.T) {
			got := transformOneTemporalValue(t, mustTemporalValue(t, input), "datetime", NewTemporalConversionContext(test.zone))
			value, _ := got.Time()
			if actual := value.Format("2006-01-02T15:04:05"); actual != test.want {
				t.Fatalf("local datetime = %s, want %s", actual, test.want)
			}
			if input.String() != before {
				t.Fatalf("source DateTimeZone mutated: got %s, want %s", input, before)
			}
		})
	}
}

func TestTableTransformColumnTypesConvertsNumericTemporalSerials(t *testing.T) {
	tests := []struct {
		name, target, want string
		serial *big.Rat
	}{
		{name: "date integer serial", target: "date", serial: big.NewRat(2, 1), want: "1900-01-01"},
		{name: "date negative fractional serial floors day", target: "date", serial: big.NewRat(-1, 4), want: "1899-12-29"},
		{name: "time fractional serial", target: "time", serial: big.NewRat(1, 2), want: "12:00:00"},
		{name: "time negative serial wraps clock", target: "time", serial: big.NewRat(-1, 4), want: "18:00:00"},
		{name: "datetime fractional serial", target: "datetime", serial: big.NewRat(3, 2), want: "1899-12-31T12:00:00"},
		{name: "datetime negative serial", target: "datetime", serial: big.NewRat(-1, 4), want: "1899-12-29T18:00:00"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := transformOneTemporalValue(t, NumberValue(test.serial), test.target, DefaultTemporalConversionContext())
			if got.String() != test.want {
				t.Fatalf("numeric serial to %s = %s, want %s", test.target, got, test.want)
			}
		})
	}
}

func TestTableTransformColumnTypesConvertsNumericSerialToDateTimeZoneInContext(t *testing.T) {
	context := NewTemporalConversionContext(time.FixedZone("UTC+05:30", 5*60*60+30*60))
	got := transformOneTemporalValue(t, NumberValue(big.NewRat(1, 2)), "datetimezone", context)
	if want := "1899-12-30T12:00:00+05:30"; got.String() != want {
		t.Fatalf("numeric serial to datetimezone = %s, want %s", got, want)
	}
}

func TestTableTransformColumnTypesRejectsInvalidNumericTemporalSerials(t *testing.T) {
	tests := []struct {
		name, target string
		serial *big.Rat
	}{
		{name: "date out of range", target: "date", serial: big.NewRat(3_000_000, 1)},
		{name: "datetime subnanosecond", target: "datetime", serial: big.NewRat(1, temporalNanosecondsPerDay*2)},
		{name: "time subnanosecond", target: "time", serial: big.NewRat(1, temporalNanosecondsPerDay*2)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			table, err := NewTable([]TableColumn{{Name: "value"}}, []Value{
				mustRecord(t, RecordField{Name: "value", Value: NumberValue(test.serial)}),
			})
			if err != nil { t.Fatal(err) }
			converted, err := table.TransformColumnTypesWithCultureAndTemporalContextLazy(
				[]TableColumnTypeTransform{{Column: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: test.target}}},
				"", DefaultTemporalConversionContext(),
			)
			if err != nil { t.Fatal(err) }
			if _, err := converted.Materialize(NewEvaluationContext(), 0); err == nil {
				t.Fatalf("invalid numeric serial %s converted to %s", test.serial, test.target)
			}
		})
	}
}

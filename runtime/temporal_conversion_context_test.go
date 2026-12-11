package runtime

import (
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
			input: mustTemporal(t, NewDate(2024, time.January, 2)),
			want: "2024-01-02T00:00:00+08:00",
		},
		{
			name: "time uses M epoch date",
			input: mustTemporal(t, NewTime(3, 4, 5, 123000000)),
			want: "1899-12-30T03:04:05.123+08:00",
		},
		{
			name: "datetime",
			input: mustTemporal(t, NewDateTime(time.Date(2024, time.January, 2, 3, 4, 5, 123000000, time.UTC))),
			want: "2024-01-02T03:04:05.123+08:00",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := transformOneTemporalValue(t, TemporalValue(test.input), "datetimezone", context)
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
	utc := transformOneTemporalValue(t, TemporalValue(input), "datetime", DefaultTemporalConversionContext())
	utcTime, _ := utc.Time()
	if got := utcTime.Format("2006-01-02T15:04:05"); got != "2023-12-31T16:30:00" {
		t.Fatalf("UTC wall clock = %s", got)
	}
	location := time.FixedZone("UTC-08", -8*60*60)
	local := transformOneTemporalValue(t, TemporalValue(input), "datetime", NewTemporalConversionContext(location))
	localTime, _ := local.Time()
	if got := localTime.Format("2006-01-02T15:04:05"); got != "2023-12-31T08:30:00" {
		t.Fatalf("local wall clock = %s", got)
	}
}

func TestTemporalConversionContextDefaultsToUTC(t *testing.T) {
	input, err := NewDate(2024, time.January, 2)
	if err != nil { t.Fatal(err) }
	got := transformOneTemporalValue(t, TemporalValue(input), "datetimezone", TemporalConversionContext{})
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

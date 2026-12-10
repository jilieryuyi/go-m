package runtime

import (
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
	input, err := NewDateTime(time.Date(2024, time.January, 2, 3, 4, 5, 123000000, time.UTC))
	if err != nil { t.Fatal(err) }
	got := transformOneTemporalValue(t, TemporalValue(input), "datetimezone", context)
	actual, _ := got.Time()
	_, offset := actual.Zone()
	if offset != 8*60*60 { t.Fatalf("offset = %d, want +08:00", offset) }
	if actual.Format("2006-01-02T15:04:05-07:00") != "2024-01-02T03:04:05+08:00" {
		t.Fatalf("datetimezone = %s", actual.Format(time.RFC3339))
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

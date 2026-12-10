package runtime

import (
 "testing"
 "time"
)

func callTemporalModuleFunction(t *testing.T, moduleName, functionName string, args ...Value) Value {
	t.Helper()
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, ok := library[moduleName]
	if !ok { t.Fatalf("missing module %s", moduleName) }
	value, ok := module.Field(functionName)
	if !ok { t.Fatalf("missing %s.%s", moduleName, functionName) }
	callable, ok := value.Function()
	if !ok { t.Fatalf("%s.%s is not callable", moduleName, functionName) }
	return callable.Call(args)
}

func assertTemporalRoundTrip(t *testing.T, module, source string, value Temporal, want string) {
	t.Helper()
	input, err := TemporalValue(value)
	if err != nil { t.Fatal(err) }
	record := callTemporalModuleFunction(t, module, source+".ToRecord", input)
	if record.Kind() != KindRecord { t.Fatalf("%s.ToRecord returned %s", source, record) }
	result := callTemporalModuleFunction(t, module, source+".FromRecord", record)
	got, ok := result.Temporal()
	if result.Kind() == KindError || !ok || got.String() != want {
		t.Fatalf("%s.FromRecord(ToRecord()) = %s, want %s", source, result, want)
	}
}

func TestTimeRecordRoundTripPreservesNanoseconds(t *testing.T) {
	value, err := NewTime(23, 59, 58, 123456789)
	if err != nil { t.Fatal(err) }
	assertTemporalRoundTrip(t, "Time", "Time", value, "23:59:58.123456789")
}

func TestDateTimeRecordRoundTripPreservesNanoseconds(t *testing.T) {
	value, err := NewDateTime(parseTemporalTestTime(t, "2024-02-29T12:34:56.987654321"))
	if err != nil { t.Fatal(err) }
	assertTemporalRoundTrip(t, "DateTime", "DateTime", value, "2024-02-29T12:34:56.987654321")
}

func TestDateTimeZoneRecordRoundTripPreservesOffset(t *testing.T) {
	value, err := NewDateTimeZone(parseTemporalTestTime(t, "2024-02-29T12:34:56.987654321-05:30"))
	if err != nil { t.Fatal(err) }
	assertTemporalRoundTrip(t, "DateTimeZone", "DateTimeZone", value, "2024-02-29T12:34:56.987654321-05:30")
}

func TestTemporalFromRecordRejectsMissingAndInvalidFields(t *testing.T) {
	tests := []struct{module, fn string; record Value}{
		{"Time", "FromRecord", mustRecordValue(t, RecordField{Name:"Hour",Value:NumberFromInt64(1)}, RecordField{Name:"Minute",Value:NumberFromInt64(2)})},
		{"DateTime", "FromRecord", mustRecordValue(t, RecordField{Name:"Year",Value:NumberFromInt64(2024)}, RecordField{Name:"Month",Value:NumberFromInt64(1)}, RecordField{Name:"Day",Value:NumberFromInt64(1)}, RecordField{Name:"Hour",Value:NumberFromInt64(0)}, RecordField{Name:"Minute",Value:NumberFromInt64(0)}, RecordField{Name:"Second",Value:NumberValue(newRatSeconds("1.0000000001"))})},
		{"DateTimeZone", "FromRecord", mustRecordValue(t, RecordField{Name:"Year",Value:NumberFromInt64(2024)}, RecordField{Name:"Month",Value:NumberFromInt64(1)}, RecordField{Name:"Day",Value:NumberFromInt64(1)}, RecordField{Name:"Hour",Value:NumberFromInt64(0)}, RecordField{Name:"Minute",Value:NumberFromInt64(0)}, RecordField{Name:"Second",Value:NumberFromInt64(0)}, RecordField{Name:"ZoneHours",Value:NumberFromInt64(15)}, RecordField{Name:"ZoneMinutes",Value:NumberFromInt64(0)})},
	}
	for _, test := range tests {
		result := callTemporalModuleFunction(t, test.module, test.fn, test.record)
		if result.Kind() != KindError { t.Errorf("%s.%s accepted invalid record: %s", test.module, test.fn, result) }
	}
}

func parseTemporalTestTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil { t.Fatal(err) }
	return parsed
}

func TestDateTimeZoneRecordRoundTripPreservesSubHourNegativeOffset(t *testing.T) {
	value, err := NewDateTimeZone(time.Date(2024, time.January, 2, 3, 4, 5, 6, time.FixedZone("", -30*60)))
	if err != nil { t.Fatal(err) }
	assertTemporalRoundTrip(t, "DateTimeZone", "DateTimeZone", value, "2024-01-02T03:04:05.000000006-00:30")
}

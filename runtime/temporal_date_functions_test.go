package runtime

import "testing"

func callDateFunction(t *testing.T, name string, args ...Value) Value {
	t.Helper()
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	module, ok := library["Date"]
	if !ok { t.Fatal("missing Date module") }
	value, ok := module.Field(name)
	if !ok { t.Fatalf("missing Date.%s", name) }
	callable, ok := value.Function()
	if !ok { t.Fatalf("Date.%s is not callable", name) }
	return callable.Call(args)
}

func TestDateToRecordAndFromRecordRoundTrip(t *testing.T) {
	date, err := ParseDateText("2024-02-29", "invariant")
	if err != nil { t.Fatal(err) }
	encoded := callDateFunction(t, "ToRecord", mustTemporalValue(t, date))
	if encoded.Kind() != KindRecord { t.Fatalf("Date.ToRecord returned %s", encoded) }
	for name, want := range map[string]int64{"Year": 2024, "Month": 2, "Day": 29} {
		field, found := encoded.Field(name)
		n, ok := field.Number()
		if !found || !ok || !n.IsInt64() || n.Num().Int64() != want {
			t.Errorf("Date.ToRecord field %s = %s, want %d", name, field, want)
		}
	}
	decoded := callDateFunction(t, "FromRecord", encoded)
	got, ok := decoded.Temporal()
	if !ok || got.Kind() != TemporalDate || got.String() != "2024-02-29" {
		t.Fatalf("Date.FromRecord returned %s", decoded)
	}
}

func TestDateFromRecordValidatesRequiredIntegerFields(t *testing.T) {
	tests := []struct{name string; record Value}{
		{"missing Day", mustRecordValue(t, RecordField{Name:"Year",Value:NumberFromInt64(2024)}, RecordField{Name:"Month",Value:NumberFromInt64(1)})},
		{"fractional month", mustRecordValue(t, RecordField{Name:"Year",Value:NumberFromInt64(2024)}, RecordField{Name:"Month",Value:NumberValue(newRatSeconds("1.5"))}, RecordField{Name:"Day",Value:NumberFromInt64(1)})},
		{"invalid calendar date", mustRecordValue(t, RecordField{Name:"Year",Value:NumberFromInt64(2023)}, RecordField{Name:"Month",Value:NumberFromInt64(2)}, RecordField{Name:"Day",Value:NumberFromInt64(29)})},
	}
	for _, test := range tests {
		if result := callDateFunction(t, "FromRecord", test.record); result.Kind() != KindError {
			t.Errorf("Date.FromRecord accepted %s: %s", test.name, result)
		}
	}
}

func mustRecordValue(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	return value
}

func TestDateCalendarComponentFunctions(t *testing.T) {
	date, err := ParseDateText("2024-02-29", "invariant")
	if err != nil { t.Fatal(err) }
	input := mustTemporalValue(t, date)
	tests := []struct{name string; want int64}{
		{"Day", 29}, {"Month", 2}, {"Year", 2024},
		{"DayOfYear", 60}, {"DaysInMonth", 29}, {"QuarterOfYear", 1},
		{"DayOfWeek", 4},
	}
	for _, test := range tests {
		result := callDateFunction(t, test.name, input)
		n, ok := result.Number()
		if result.Kind() == KindError || !ok || !n.IsInt64() || n.Num().Int64() != test.want {
			t.Errorf("Date.%s = %s, want %d", test.name, result, test.want)
		}
	}
	// 2024-02-29 is Thursday (4 with Sunday=0); with Monday as day zero it is 3.
	result := callDateFunction(t, "DayOfWeek", input, NumberFromInt64(1))
	n, ok := result.Number()
	if !ok || !n.IsInt64() || n.Num().Int64() != 3 {
		t.Fatalf("Date.DayOfWeek with Monday origin = %s, want 3", result)
	}
	if result := callDateFunction(t, "DayOfWeek", input, NumberFromInt64(7)); result.Kind() != KindError {
		t.Fatalf("Date.DayOfWeek accepted invalid origin: %s", result)
	}
}

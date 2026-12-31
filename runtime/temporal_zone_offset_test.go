package runtime

import (
	"testing"
	"time"
)

func TestTemporalZoneOffsetRequiresConsistentComponentSigns(t *testing.T) {
	cases := []struct {
		hours, minutes int64
		want int
		wantErr bool
	}{
		{8, 30, 8*3600 + 30*60, false},
		{5, 45, 5*3600 + 45*60, false},
		{-3, -30, -(3*3600 + 30*60), false},
		{-3, -45, -(3*3600 + 45*60), false},
		{0, -30, -30*60, false},
		{14, 0, 14*3600, false},
		{-14, 0, -14*3600, false},
		{-3, 30, 0, true},
		{3, -30, 0, true},
		{14, 1, 0, true},
		{-14, -1, 0, true},
		{0, 60, 0, true},
	}
	for _, test := range cases {
		got, err := temporalZoneOffset(test.hours, test.minutes)
		if (err != nil) != test.wantErr || (!test.wantErr && got != test.want) {
			t.Errorf("temporalZoneOffset(%d,%d) = %d, %v; want %d (error=%v)", test.hours,test.minutes,got,err,test.want,test.wantErr)
		}
	}
}

func TestDateTimeAddZoneRejectsOpposingOffsetSigns(t *testing.T) {
	datetime, err := ParseDateTimeText("2024-03-01T12:30:00", "invariant")
	if err != nil { t.Fatal(err) }
	value, err := TemporalValue(datetime)
	if err != nil { t.Fatal(err) }
	result := callTemporalModuleFunction(t,"DateTime","AddZone",value,NumberFromInt64(-5),NumberFromInt64(30))
	if result.Kind()!=KindError { t.Fatalf("AddZone accepted opposing offset signs: %s",result) }
	valid := callTemporalModuleFunction(t,"DateTime","AddZone",value,NumberFromInt64(0),NumberFromInt64(-30))
	got,ok:=valid.Temporal()
	if !ok || got.String()!="2024-03-01T12:30:00-00:30" { t.Fatalf("AddZone zero-hour negative offset = %s",valid) }
}

func TestDateTimeZoneSwitchZoneRejectsOpposingOffsetSigns(t *testing.T) {
	zoned, err := ParseDateTimeZoneText("2024-03-01T12:30:00+08:00")
	if err != nil { t.Fatal(err) }
	value, err := TemporalValue(zoned)
	if err != nil { t.Fatal(err) }
	result := callTemporalModuleFunction(t,"DateTimeZone","SwitchZone",value,NumberFromInt64(5),NumberFromInt64(-30))
	if result.Kind()!=KindError { t.Fatalf("SwitchZone accepted opposing offset signs: %s",result) }
	valid := callTemporalModuleFunction(t,"DateTimeZone","SwitchZone",value,NumberFromInt64(-3),NumberFromInt64(-30))
	got,ok:=valid.Temporal()
	if !ok || got.String()!="2024-03-01T01:00:00-03:30" { t.Fatalf("SwitchZone negative offset = %s",valid) }
}

func TestDateTimeZoneFromRecordRejectsOpposingOffsetSigns(t *testing.T) {
	record,err:=RecordValue(
		RecordField{Name:"Year",Value:NumberFromInt64(2024)},
		RecordField{Name:"Month",Value:NumberFromInt64(int64(time.March))},
		RecordField{Name:"Day",Value:NumberFromInt64(1)},
		RecordField{Name:"Hour",Value:NumberFromInt64(12)},
		RecordField{Name:"Minute",Value:NumberFromInt64(30)},
		RecordField{Name:"Second",Value:NumberFromInt64(0)},
		RecordField{Name:"ZoneHours",Value:NumberFromInt64(-3)},
		RecordField{Name:"ZoneMinutes",Value:NumberFromInt64(30)},
	)
	if err!=nil { t.Fatal(err) }
	result:=callTemporalModuleFunction(t,"DateTimeZone","FromRecord",record)
	if result.Kind()!=KindError { t.Fatalf("FromRecord accepted opposing offset signs: %s",result) }
	record,err=RecordValue(
		RecordField{Name:"Year",Value:NumberFromInt64(2024)},
		RecordField{Name:"Month",Value:NumberFromInt64(int64(time.March))},
		RecordField{Name:"Day",Value:NumberFromInt64(1)},
		RecordField{Name:"Hour",Value:NumberFromInt64(12)},
		RecordField{Name:"Minute",Value:NumberFromInt64(30)},
		RecordField{Name:"Second",Value:NumberFromInt64(0)},
		RecordField{Name:"ZoneHours",Value:NumberFromInt64(0)},
		RecordField{Name:"ZoneMinutes",Value:NumberFromInt64(-30)},
	)
	if err!=nil { t.Fatal(err) }
	result=callTemporalModuleFunction(t,"DateTimeZone","FromRecord",record)
	got,ok:=result.Temporal()
	if !ok || got.String()!="2024-03-01T12:30:00-00:30" { t.Fatalf("FromRecord zero-hour negative offset = %s",result) }
}


// Switching a DateTimeZone changes its wall-clock representation and offset,
// but must preserve the represented instant exactly, including across dates.
func TestDateTimeZoneSwitchZonePreservesInstantAndCalendarRollover(t *testing.T) {
	cases := []struct {
		name string
		input string
		hours int64
		minutes int64
		want string
	}{
		{
			name: "quarter-hour positive offset",
			input: "2024-03-01T12:30:00+08:00",
			hours: 5, minutes: 45,
			want: "2024-03-01T10:15:00+05:45",
		},
		{
			name: "half-hour negative offset",
			input: "2024-03-01T12:30:00+08:00",
			hours: -3, minutes: -30,
			want: "2024-03-01T01:00:00-03:30",
		},
		{
			name: "crosses to previous calendar date",
			input: "2024-01-01T00:15:00+14:00",
			hours: -12, minutes: 0,
			want: "2023-12-30T22:15:00-12:00",
		},
		{
			name: "maximum positive offset",
			input: "2023-12-30T22:15:00-12:00",
			hours: 14, minutes: 0,
			want: "2024-01-01T00:15:00+14:00",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			original, err := ParseDateTimeZoneText(test.input)
			if err != nil { t.Fatal(err) }
			originalTime, ok := original.Time()
			if !ok { t.Fatal("parsed DateTimeZone has no time value") }
			value, err := TemporalValue(original)
			if err != nil { t.Fatal(err) }

			result := callTemporalModuleFunction(t, "DateTimeZone", "SwitchZone",
				value, NumberFromInt64(test.hours), NumberFromInt64(test.minutes))
			got, ok := result.Temporal()
			if !ok || got.Kind() != TemporalDateTimeZone {
				t.Fatalf("SwitchZone returned %s, want DateTimeZone", result)
			}
			if got.String() != test.want {
				t.Fatalf("SwitchZone = %s, want %s", got.String(), test.want)
			}
			gotTime, _ := got.Time()
			if !originalTime.Equal(gotTime) {
				t.Fatalf("SwitchZone changed instant: before %s (%s), after %s (%s)",
					originalTime.UTC(), originalTime, gotTime.UTC(), gotTime)
			}
		})
	}
}

func TestTemporalZoneOffsetRejectsOutOfRangeMinuteComponents(t *testing.T) {
	for _, test := range []struct{ hours, minutes int64 }{
		{0, 60}, {0, -60}, {14, 1}, {-14, -1}, {15, 0}, {-15, 0},
	} {
		if _, err := temporalZoneOffset(test.hours, test.minutes); err == nil {
			t.Errorf("temporalZoneOffset(%d, %d) unexpectedly succeeded", test.hours, test.minutes)
		}
	}
}

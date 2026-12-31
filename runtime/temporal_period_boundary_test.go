package runtime

import (
	"testing"
	"time"
)

func TestDateAddWeeks(t *testing.T) {
	date,err:=NewDate(2024,time.February,29);if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(date)
	result:=callDateFunction(t,"AddWeeks",input,NumberFromInt64(1))
	temporalValueString(t,result,"2024-03-07")
}

func TestDateAddWeeksPreservesDateTimeKinds(t *testing.T) {
	dt,err:=NewDateTime(time.Date(2024,2,29,8,9,10,123,time.UTC));if err!=nil{t.Fatal(err)}
	dtValue,_:=TemporalValue(dt)
	temporalValueString(t,callDateFunction(t,"AddWeeks",dtValue,NumberFromInt64(1)),"2024-03-07T08:09:10.000000123")
	dtz,err:=NewDateTimeZone(time.Date(2024,2,29,8,9,10,0,time.FixedZone("",-7*3600)));if err!=nil{t.Fatal(err)}
	dtzValue,_:=TemporalValue(dtz)
	temporalValueString(t,callDateFunction(t,"AddWeeks",dtzValue,NumberFromInt64(1)),"2024-03-07T08:09:10-07:00")
}

func TestDateWeekBoundariesPreserveKind(t *testing.T) {
	date,err:=NewDate(2024,time.March,1);if err!=nil{t.Fatal(err)}
	dateValue,_:=TemporalValue(date)
	temporalValueString(t,callDateFunction(t,"StartOfWeek",dateValue,NumberFromInt64(1)),"2024-02-26")
	temporalValueString(t,callDateFunction(t,"EndOfWeek",dateValue,NumberFromInt64(1)),"2024-03-03")

	dt,err:=NewDateTime(time.Date(2024,3,1,14,15,16,123,time.UTC));if err!=nil{t.Fatal(err)}
	dtValue,_:=TemporalValue(dt)
	temporalValueString(t,callDateFunction(t,"StartOfWeek",dtValue,NumberFromInt64(1)),"2024-02-26T00:00:00")
	temporalValueString(t,callDateFunction(t,"EndOfWeek",dtValue,NumberFromInt64(1)),"2024-03-03T23:59:59.9999999")
}

func TestDateQuarterAndDayBoundaries(t *testing.T) {
	dt,err:=NewDateTime(time.Date(2024,5,17,14,15,16,123456789,time.UTC));if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(dt)
	temporalValueString(t,callDateFunction(t,"StartOfQuarter",input),"2024-04-01T00:00:00")
	temporalValueString(t,callDateFunction(t,"EndOfQuarter",input),"2024-06-30T23:59:59.9999999")
	temporalValueString(t,callDateFunction(t,"StartOfDay",input),"2024-05-17T00:00:00")
	temporalValueString(t,callDateFunction(t,"EndOfDay",input),"2024-05-17T23:59:59.9999999")
}

func TestDateTimeZoneWeekBoundaryPreservesOffset(t *testing.T) {
	base:=time.Date(2024,3,1,14,15,16,0,time.FixedZone("",5*3600+30*60))
	dtz,err:=NewDateTimeZone(base);if err!=nil{t.Fatal(err)}
	input,_:=TemporalValue(dtz)
	temporalValueString(t,callDateFunction(t,"StartOfWeek",input,NumberFromInt64(1)),"2024-02-26T00:00:00+05:30")
	temporalValueString(t,callDateFunction(t,"EndOfWeek",input,NumberFromInt64(1)),"2024-03-03T23:59:59.9999999+05:30")
}

func TestDateCalendarArithmeticPreservesDateTimeComponents(t *testing.T) {
	base, err := NewDateTime(time.Date(2024, 1, 31, 8, 9, 10, 123456789, time.UTC))
	if err != nil { t.Fatal(err) }
	input, _ := TemporalValue(base)
	tests := []struct { name, want string; amount int64 }{
		{"AddDays", "2024-02-01T08:09:10.123456789", 1},
		{"AddMonths", "2024-02-29T08:09:10.123456789", 1},
		{"AddYears", "2025-01-31T08:09:10.123456789", 1},
		{"AddQuarters", "2024-04-30T08:09:10.123456789", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			temporalValueString(t, callDateFunction(t, test.name, input, NumberFromInt64(test.amount)), test.want)
		})
	}
}

func TestDateCalendarArithmeticPreservesDateTimeZoneOffset(t *testing.T) {
	zone := time.FixedZone("", 5*3600+30*60)
	base, err := NewDateTimeZone(time.Date(2024, 1, 31, 8, 9, 10, 123456789, zone))
	if err != nil { t.Fatal(err) }
	input, _ := TemporalValue(base)
	tests := []struct { name, want string }{
		{"AddDays", "2024-02-01T08:09:10.123456789+05:30"},
		{"AddMonths", "2024-02-29T08:09:10.123456789+05:30"},
		{"AddYears", "2025-01-31T08:09:10.123456789+05:30"},
		{"AddQuarters", "2024-04-30T08:09:10.123456789+05:30"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			temporalValueString(t, callDateFunction(t, test.name, input, NumberFromInt64(1)), test.want)
		})
	}
}

func TestDateCalendarArithmeticStillRejectsInvalidAmount(t *testing.T) {
	date, err := NewDate(2024, time.January, 31)
	if err != nil { t.Fatal(err) }
	input, _ := TemporalValue(date)
	for _, name := range []string{"AddDays", "AddMonths", "AddYears", "AddQuarters"} {
		if result := callDateFunction(t, name, input, NumberValue(newRatSeconds("1.5"))); result.Kind() != KindError {
			t.Errorf("Date.%s accepted fractional amount: %s", name, result)
		}
	}
}

func TestDateMonthAndYearBoundariesPreserveDateTimeKind(t *testing.T) {
	base := time.Date(2024, 2, 15, 14, 15, 16, 123456789, time.UTC)
	dt, err := NewDateTime(base)
	if err != nil { t.Fatal(err) }
	input := mustTemporalValue(t, dt)
	for _, test := range []struct{name, want string}{
		{"StartOfMonth", "2024-02-01T00:00:00"},
		{"EndOfMonth", "2024-02-29T23:59:59.9999999"},
		{"StartOfYear", "2024-01-01T00:00:00"},
		{"EndOfYear", "2024-12-31T23:59:59.9999999"},
	} {
		t.Run(test.name, func(t *testing.T) {
			temporalValueString(t, callDateFunction(t, test.name, input), test.want)
		})
	}
}

func TestDateMonthAndYearBoundariesPreserveDateTimeZoneOffset(t *testing.T) {
	zone := time.FixedZone("", -7*3600)
	base := time.Date(2024, 2, 15, 14, 15, 16, 123456789, zone)
	dtz, err := NewDateTimeZone(base)
	if err != nil { t.Fatal(err) }
	input := mustTemporalValue(t, dtz)
	for _, test := range []struct{name, want string}{
		{"StartOfMonth", "2024-02-01T00:00:00-07:00"},
		{"EndOfMonth", "2024-02-29T23:59:59.9999999-07:00"},
		{"StartOfYear", "2024-01-01T00:00:00-07:00"},
		{"EndOfYear", "2024-12-31T23:59:59.9999999-07:00"},
	} {
		t.Run(test.name, func(t *testing.T) {
			temporalValueString(t, callDateFunction(t, test.name, input), test.want)
		})
	}
}

func TestDateCalendarArithmeticDoesNotApplyNamedZoneDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil { t.Skipf("IANA timezone data unavailable: %v", err) }
	inputTime := time.Date(2024, time.March, 9, 12, 30, 0, 123456789, location)
	inputTemporal, err := NewDateTimeZone(inputTime)
	if err != nil { t.Fatal(err) }
	input := mustTemporalValue(t, inputTemporal)
	result := callDateFunction(t, "AddDays", input, NumberFromInt64(1))
	temporalValueString(t, result, "2024-03-10T12:30:00.123456789-05:00")
}

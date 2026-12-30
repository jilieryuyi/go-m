package runtime

import (
	"testing"
	"time"
)

func TestTemporalConstructorsValidateCalendarAndClockFields(t *testing.T) {
	if _, err := NewDate(2024, time.February, 29); err != nil { t.Fatalf("leap day: %v", err) }
	if _, err := NewDate(2023, time.February, 29); err == nil { t.Fatal("accepted invalid leap day") }
	if _, err := NewDate(2024, time.Month(13), 1); err == nil { t.Fatal("accepted invalid month") }
	if _, err := NewTime(23, 59, 59, 999999999); err != nil { t.Fatalf("last nanosecond of day: %v", err) }
	for _, parts := range [][4]int{{24, 0, 0, 0}, {12, 60, 0, 0}, {12, 0, 60, 0}, {12, 0, 0, 1000000000}} {
		if _, err := NewTime(parts[0], parts[1], parts[2], parts[3]); err == nil { t.Errorf("accepted invalid time components %v", parts) }
	}
}

func TestParseDateTextUsesExplicitCultureLayouts(t *testing.T) {
	tests := []struct{ input, culture, want string }{
		{"2024-02-29", "invariant", "2024-02-29"},
		{"2/29/2024", "en-US", "2024-02-29"},
		{"29.02.2024", "de-DE", "2024-02-29"},
		{"29/02/2024", "fr-FR", "2024-02-29"},
	}
	for _, test := range tests {
		got, err := ParseDateText(test.input, test.culture)
		if err != nil { t.Errorf("%s (%s): %v", test.input, test.culture, err); continue }
		if got.String() != test.want { t.Errorf("%s (%s) = %s, want %s", test.input, test.culture, got, test.want) }
	}
	if _, err := ParseDateText("01/02/2024", "unknown"); err == nil { t.Fatal("accepted unknown culture") }
	if _, err := ParseDateText("2024-02-30", "invariant"); err == nil { t.Fatal("accepted impossible date") }
}

func TestParseTimeTextPreservesFractionalSeconds(t *testing.T) {
	got, err := ParseTimeText("23:59:58.123456789")
	if err != nil { t.Fatal(err) }
	if got.String() != "23:59:58.123456789" { t.Fatalf("got %s", got) }
	if _, err := ParseTimeText("24:00:00"); err == nil { t.Fatal("accepted out-of-range hour") }
}

func TestParseDateTimeAndDateTimeZoneKeepTheirDomains(t *testing.T) {
	datetime, err := ParseDateTimeText("2024-03-01 12:30:45.123", "invariant")
	if err != nil { t.Fatal(err) }
	if datetime.Kind() != TemporalDateTime || datetime.String() != "2024-03-01T12:30:45.123" {
		t.Fatalf("unexpected datetime: kind=%d value=%s", datetime.Kind(), datetime)
	}
	zoned, err := ParseDateTimeZoneText("2024-03-01T12:30:45+08:00")
	if err != nil { t.Fatal(err) }
	if zoned.Kind() != TemporalDateTimeZone || zoned.String() != "2024-03-01T12:30:45+08:00" {
		t.Fatalf("unexpected datetimezone: kind=%d value=%s", zoned.Kind(), zoned)
	}
	if _, err := ParseDateTimeZoneText("2024-03-01T12:30:45"); err == nil { t.Fatal("accepted datetimezone without explicit offset") }
}

func TestTemporalAccessorsReturnValueCopies(t *testing.T) {
	value, err := ParseDateTimeZoneText("2024-03-01T12:30:45+08:00")
	if err != nil { t.Fatal(err) }
	got, ok := value.Time()
	if !ok { t.Fatal("valid temporal has no time") }
	got = got.Add(time.Hour)
	again, _ := value.Time()
	if again.Hour() != 12 { t.Fatalf("accessor mutation leaked: %s", again) }
}

func TestNewDateTimeZoneFreezesNamedZoneOffset(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil { t.Skipf("IANA timezone data unavailable: %v", err) }
	input := time.Date(2024, time.March, 9, 12, 0, 0, 0, location)
	value, err := NewDateTimeZone(input)
	if err != nil { t.Fatal(err) }
	stored, ok := value.Time()
	if !ok { t.Fatal("missing temporal time") }
	_, offset := stored.Zone()
	if offset != -5*60*60 { t.Fatalf("stored offset = %d, want -18000", offset) }
	nextCalendarDay := stored.AddDate(0, 0, 1)
	_, nextOffset := nextCalendarDay.Zone()
	if nextOffset != offset {
		t.Fatalf("fixed DateTimeZone offset changed across DST boundary: before=%d after=%d", offset, nextOffset)
	}
	if got := nextCalendarDay.Format(time.RFC3339); got != "2024-03-10T12:00:00-05:00" {
		t.Fatalf("calendar arithmetic representation = %s", got)
	}
}

func TestNewDateTimeZoneRejectsSubMinuteOffsets(t *testing.T) {
	value := time.Date(2024, time.January, 1, 12, 0, 0, 0, time.FixedZone("odd-offset", 30))
	if _, err := NewDateTimeZone(value); err == nil {
		t.Fatal("accepted a DateTimeZone offset with second-level precision")
	}
}


func TestParseDateTimeZoneTextWithCultureAndContext(t *testing.T) {
	location := time.FixedZone("UTC+08", 8*60*60)
	context := NewTemporalConversionContext(location)

	localized, err := ParseDateTimeZoneTextWithCultureAndContext("29.02.2024 12:34:56.125", "de-DE", context)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := localized.String(), "2024-02-29T12:34:56.125+08:00"; got != want {
		t.Fatalf("localized datetimezone = %s, want %s", got, want)
	}

	explicit, err := ParseDateTimeZoneTextWithCultureAndContext("2024-02-29T12:34:56-05:00", "de-DE", context)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := explicit.String(), "2024-02-29T12:34:56-05:00"; got != want {
		t.Fatalf("explicit datetimezone = %s, want %s", got, want)
	}

	if _, err := ParseDateTimeZoneTextWithCultureAndContext("29.02.2024 12:34:56", "xx-XX", context); err == nil {
		t.Fatal("accepted an unsupported culture")
	}
	if _, err := ParseDateTimeZoneTextWithCultureAndContext("31.02.2024 12:34:56", "de-DE", context); err == nil {
		t.Fatal("accepted an impossible calendar date")
	}
}


func TestParseDateTimeZoneTextWithCultureAndContextRejectsDSTGapAndOverlap(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("IANA timezone data unavailable: %v", err)
	}
	context := NewTemporalConversionContext(location)

	if _, err := ParseDateTimeZoneTextWithCultureAndContext("2024-03-10 02:30:00", "invariant", context); err == nil {
		t.Fatal("accepted nonexistent local time during spring DST transition")
	}
	if _, err := ParseDateTimeZoneTextWithCultureAndContext("2024-11-03 01:30:00", "invariant", context); err == nil {
		t.Fatal("accepted ambiguous local time during autumn DST transition")
	}

	normal, err := ParseDateTimeZoneTextWithCultureAndContext("2024-03-10 03:30:00", "invariant", context)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := normal.String(), "2024-03-10T03:30:00-04:00"; got != want {
		t.Fatalf("normal post-transition time = %s, want %s", got, want)
	}

	// An explicit offset disambiguates the repeated wall-clock hour and must
	// remain authoritative even when the host location has a DST overlap.
	explicit, err := ParseDateTimeZoneTextWithCultureAndContext("2024-11-03T01:30:00-05:00", "invariant", context)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := explicit.String(), "2024-11-03T01:30:00-05:00"; got != want {
		t.Fatalf("explicit overlap offset = %s, want %s", got, want)
	}
}


func TestDateTimeZoneFromTemporalUsesConversionContext(t *testing.T) {
	location := time.FixedZone("UTC+05:30", 5*60*60+30*60)
	context := NewTemporalConversionContext(location)

	wallClock, err := NewDateTime(time.Date(2024, time.June, 1, 12, 34, 56, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	converted, err := DateTimeZoneFromTemporal(wallClock, context)
	if err != nil { t.Fatal(err) }
	if got, want := converted.String(), "2024-06-01T12:34:56+05:30"; got != want {
		t.Fatalf("DateTimeZone.From(DateTime) = %s, want %s", got, want)
	}

	date, err := NewDate(2024, time.June, 1)
	if err != nil { t.Fatal(err) }
	converted, err = DateTimeZoneFromTemporal(date, context)
	if err != nil { t.Fatal(err) }
	if got, want := converted.String(), "2024-06-01T00:00:00+05:30"; got != want {
		t.Fatalf("DateTimeZone.From(Date) = %s, want %s", got, want)
	}

	clock, err := NewTime(8, 9, 10, 0)
	if err != nil { t.Fatal(err) }
	converted, err = DateTimeZoneFromTemporal(clock, context)
	if err != nil { t.Fatal(err) }
	if got, want := converted.String(), "1899-12-30T08:09:10+05:30"; got != want {
		t.Fatalf("DateTimeZone.From(Time) = %s, want %s", got, want)
	}

	explicit, err := ParseDateTimeZoneText("2024-06-01T12:34:56-04:00")
	if err != nil { t.Fatal(err) }
	converted, err = DateTimeZoneFromTemporal(explicit, context)
	if err != nil { t.Fatal(err) }
	if got, want := converted.String(), "2024-06-01T12:34:56-04:00"; got != want {
		t.Fatalf("DateTimeZone.From(DateTimeZone) = %s, want %s", got, want)
	}
}

func TestDateTimeZoneFromTemporalRejectsLocalDSTGap(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil { t.Skipf("IANA timezone data unavailable: %v", err) }
	context := NewTemporalConversionContext(location)
	wallClock, err := NewDateTime(time.Date(2024, time.March, 10, 2, 30, 0, 0, time.UTC))
	if err != nil { t.Fatal(err) }
	if _, err := DateTimeZoneFromTemporal(wallClock, context); err == nil {
		t.Fatal("accepted DateTime wall-clock value in DST gap")
	}
}


func TestDateTimeZoneToLocalUsesConversionContext(t *testing.T) {
	value, err := ParseDateTimeZoneText("2024-06-01T12:00:00Z")
	if err != nil { t.Fatal(err) }
	location := time.FixedZone("UTC-03", -3*60*60)
	converted, err := DateTimeZoneToLocal(value, NewTemporalConversionContext(location))
	if err != nil { t.Fatal(err) }
	if got, want := converted.String(), "2024-06-01T09:00:00-03:00"; got != want {
		t.Fatalf("DateTimeZone.ToLocal = %s, want %s", got, want)
	}
}

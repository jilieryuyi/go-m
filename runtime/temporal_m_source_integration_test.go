package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evaluateSourceWithStandardLibrary(t *testing.T, source string) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
	library, err := NewStandardLibrary()
	if err != nil { t.Fatal(err) }
	environment := NewEnvironment(nil)
	for name, module := range library {
		if err := environment.Define(name, module); err != nil { t.Fatalf("install module %s: %v", name, err) }
	}
	return NewEvaluator().Evaluate(program.Expression, environment)
}

func TestTemporalStandardLibraryMSourceEndToEnd(t *testing.T) {
	tests := []struct { name, source, want string }{
		{
			"AddZone preserves wall clock and negative offset",
			`DateTime.AddZone(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0]), 0, -30)`,
			"2024-03-01T12:30:00-00:30",
		},
		{
			"SwitchZone preserves instant",
			`DateTimeZone.SwitchZone(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = 8, ZoneMinutes = 0]), -3, -30)`,
			"2024-03-01T01:00:00-03:30",
		},
		{
			"ToUtc preserves instant",
			`DateTimeZone.ToUtc(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = 8, ZoneMinutes = 0]))`,
			"2024-03-01T04:30:00Z",
		},
		{
			"RemoveZone preserves local fields",
			`DateTimeZone.RemoveZone(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = -3, ZoneMinutes = -30]))`,
			"2024-03-01T12:30:00",
		},
		{
			"calendar month addition clamps leap day",
			`Date.AddMonths(Date.FromRecord([Year = 2024, Month = 1, Day = 31]), 1)`,
			"2024-02-29",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			value, ok := got.Temporal()
			if !ok || value.String() != test.want { t.Fatalf("Evaluate(%s) = %s; want %s", test.source, got, test.want) }
		})
	}
}

func TestTemporalStandardLibraryMSourceRejectsContradictoryOffset(t *testing.T) {
	source := `DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = -3, ZoneMinutes = 30])`
	got, err := evaluateSourceWithStandardLibrary(t, source)
	if err == nil && got.Kind() != KindError { t.Fatalf("M expression accepted contradictory offset: %s", got) }
	if err != nil { return }
	t.Fatalf("M expression returned error value unexpectedly: %s", got)
}

func TestTemporalCustomFormatOptionalFractionAndZoneDesignator(t *testing.T) {
	tests := []struct { name, source, want string }{
		{
			"optional fraction and UTC designator",
			`DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 45.123, ZoneHours = 0, ZoneMinutes = 0]), "H:mm:ss.FFF K")`,
			"12:30:45.123 Z",
		},
		{
			"zero optional fraction removes decimal point",
			`DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 45, ZoneHours = 0, ZoneMinutes = 0]), "H:mm:ss.FFF K")`,
			"12:30:45 Z",
		},
		{
			"nonzero offset designator",
			`DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 45, ZoneHours = 8, ZoneMinutes = 0]), "H:mm:ss K")`,
			"12:30:45 +08:00",
		},
		{
			"DateTime has no zone designator",
			`DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 8, Minute = 5, Second = 0]), "H:mm:ss K")`,
			"8:05:00 ",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			actual, ok := got.Text()
			if !ok || actual != test.want { t.Fatalf("Evaluate(%s) = %q; want %q", test.source, actual, test.want) }
		})
	}
}

func TestTemporalCultureNamesAndAMPMFormatting(t *testing.T) {
	tests := []struct { name, source, want string }{
		{"English full names", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "dddd, MMMM d, yyyy h:mm tt", "en-US")`, "Friday, March 1, 2024 1:05 PM"},
		{"German full names and designator", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "dddd, MMMM d, yyyy h:mm tt", "de-DE")`, "Freitag, März 1, 2024 1:05 nachm."},
		{"French full names", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "dddd, MMMM d, yyyy h:mm tt", "fr-FR")`, "vendredi, mars 1, 2024 1:05 PM"},
		{"French short names", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "ddd, MMM d", "fr-FR")`, "ven., mars 1"},
		{"literal PM is not treated as a designator", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "'PM' h:mm tt", "de-DE")`, "PM 1:05 nachm."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			actual, ok := got.Text()
			if !ok || actual != test.want { t.Fatalf("Evaluate(%s) = %q; want %q", test.source, actual, test.want) }
		})
	}
}

func TestTemporalCustomFormatLiteralIsolation(t *testing.T) {
	tests := []struct { name, source, want string }{
		{"quoted English month remains literal in German culture", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "'January' 'Friday' 'PM' MMMM d", "de-DE")`, "January Friday PM März 1"},
		{"escaped format token remains literal", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "\\M \\P h:mm tt", "de-DE")`, "M P 1:05 nachm."},
		{"doubled quote inside quoted literal", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "'it''s' dddd", "en-US")`, "it's Friday"},
		{"quoted marker-like token remains literal", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 0]), "'MMMM' 'dddd' h:mm tt", "fr-FR")`, "MMMM dddd 1:05 PM"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			actual, ok := got.Text()
			if !ok || actual != test.want { t.Fatalf("Evaluate(%s) = %q; want %q", test.source, actual, test.want) }
		})
	}
}

func TestTemporalInvariantStandardFormats(t *testing.T) {
	tests := []struct { name, source, want string }{
		{"round trip datetimezone preserves numeric offset", `DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 45.1234567, ZoneHours = 8, ZoneMinutes = 0]), "O")`, "2024-03-01T12:30:45.1234567+08:00"},
		{"sortable datetime omits offset", `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 45]), "s")`, "2024-03-01T12:30:45"},
		{"universal sortable converts to UTC", `DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = 8, ZoneMinutes = 0]), "u")`, "2024-03-01 04:30:00Z"},
		{"RFC format uses GMT", `DateTimeZone.ToText(DateTimeZone.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 12, Minute = 30, Second = 0, ZoneHours = 8, ZoneMinutes = 0]), "R")`, "Fri, 01 Mar 2024 04:30:00 GMT"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			actual, ok := got.Text()
			if !ok || actual != test.want { t.Fatalf("Evaluate(%s) = %q; want %q", test.source, actual, test.want) }
		})
	}
}

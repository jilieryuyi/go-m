package runtime

import "testing"

func TestDurationStandardLibraryMSourceConversions(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{"number is interpreted as days", `Duration.ToText(Duration.From(1.5))`, `"1.12:00:00"`},
		{"negative number is interpreted as negative days", `Duration.ToText(Duration.From(-0.5))`, `"-0.12:00:00"`},
		{"text converts through Duration.From", `Duration.ToText(Duration.From("2.03:04:05.25"))`, `"2.03:04:05.25"`},
		{"FromText preserves fractional seconds", `Duration.ToText(Duration.FromText("-0.00:00:00.125"))`, `"-0.00:00:00.125"`},
		{"null remains null", `Duration.From(null)`, `null`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			if actual := got.String(); actual != test.want {
				t.Fatalf("Evaluate(%s) = %s, want %s", test.source, actual, test.want)
			}
		})
	}
}

func TestDurationComponentAndTotalFunctionsFromMSource(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{"negative day component", `Duration.Days(Duration.FromText("-2.03:04:05.125"))`, "-2"},
		{"negative hour component", `Duration.Hours(Duration.FromText("-2.03:04:05.125"))`, "-3"},
		{"negative minute component", `Duration.Minutes(Duration.FromText("-2.03:04:05.125"))`, "-4"},
		{"negative fractional second component", `Duration.Seconds(Duration.FromText("-2.03:04:05.125"))`, "-41/8"},
		{"total days retains fraction", `Duration.TotalDays(Duration.FromText("1.12:00:00"))`, "3/2"},
		{"total hours retains fraction", `Duration.TotalHours(Duration.FromText("-0.01:30:00"))`, "-3/2"},
		{"total minutes retains fraction", `Duration.TotalMinutes(Duration.FromText("0.00:01:30"))`, "3/2"},
		{"total seconds", `Duration.TotalSeconds(Duration.FromText("0.00:00:01.125"))`, "9/8"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil { t.Fatalf("evaluate %s: %v", test.source, err) }
			number, ok := got.Number()
			if !ok || number.RatString() != test.want {
				t.Fatalf("Evaluate(%s) = %s, want exact number %s", test.source, got, test.want)
			}
		})
	}
}

func TestDurationFromRejectsUnsupportedKindsFromMSource(t *testing.T) {
	for _, source := range []string{`Duration.From([value = 1])`, `Duration.From(true)`} {
		if _, err := evaluateSourceWithStandardLibrary(t, source); err == nil {
			t.Errorf("Evaluate(%s) unexpectedly succeeded", source)
		}
	}
}

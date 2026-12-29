package runtime

import "testing"

func TestTemporalGeneralStandardFormatsIncludeDateAndTime(t *testing.T) {
	base := `DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6])`
	for _, test := range []struct{ specifier, want string }{
		{specifier: "g", want: "3/1/2024 1:05 PM"},
		{specifier: "G", want: "3/1/2024 1:05:06 PM"},
	} {
		source := "DateTime.ToText(" + base + ", \"" + test.specifier + "\", \"en-US\")"
		got, err := evaluateSourceWithStandardLibrary(t, source)
		if err != nil { t.Fatalf("%s: evaluate %s: %v", test.specifier, source, err) }
		actual, ok := got.Text()
		if !ok || actual != test.want { t.Errorf("%s: got %q, want %q", test.specifier, actual, test.want) }
	}
}

func TestTemporalGeneralStandardFormatsRejectDateAndTimeOnlyValues(t *testing.T) {
	for _, source := range []string{
		`Date.ToText(Date.FromRecord([Year = 2024, Month = 3, Day = 1]), "g", "en-US")`,
		`Time.ToText(Time.FromRecord([Hour = 13, Minute = 5, Second = 6]), "G", "en-US")`,
	} {
		if _, err := evaluateSourceWithStandardLibrary(t, source); err == nil {
			t.Errorf("expected incompatible standard format to fail: %s", source)
		}
	}
}

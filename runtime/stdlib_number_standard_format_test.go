package runtime

import "testing"

func TestNumberToTextFixedAndGroupedFormats(t *testing.T) {
	tests := []struct {
		name, number, format, culture, want string
	}{
		{name: "fixed default precision", number: "1234.5", format: "F", culture: "en-US", want: "1234.50"},
		{name: "fixed explicit precision", number: "1.235", format: "F2", culture: "en-US", want: "1.24"},
		{name: "fixed ties to even down", number: "1.245", format: "F2", culture: "en-US", want: "1.24"},
		{name: "fixed ties to even up", number: "1.255", format: "F2", culture: "en-US", want: "1.26"},
		{name: "fixed negative", number: "-0.125", format: "F2", culture: "en-US", want: "-0.12"},
		{name: "grouped default", number: "1234567.8", format: "N", culture: "en-US", want: "1,234,567.80"},
		{name: "grouped german", number: "1234567.8", format: "N2", culture: "de-DE", want: "1.234.567,80"},
		{name: "grouped french", number: "1234567.8", format: "N1", culture: "fr-FR", want: "1\u202f234\u202f567,8"},
		{name: "zero precision", number: "1234.5", format: "N0", culture: "en-US", want: "1,234"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			number, err := NumberFromString(test.number)
			if err != nil { t.Fatal(err) }
			got, err := numberToTextValue([]Value{number, TextValue(test.format), TextValue(test.culture)})
			if err != nil { t.Fatalf("Number.ToText: %v", err) }
			text, ok := got.Text()
			if !ok || text != test.want { t.Fatalf("Number.ToText = %q, want %q", text, test.want) }
		})
	}
}

func TestNumberToTextRejectsInvalidStandardFormats(t *testing.T) {
	for _, format := range []string{"X", "F-1", "N100", "F2x", "G2"} {
		if _, err := numberToTextValue([]Value{NumberFromInt64(12), TextValue(format), TextValue("en-US")}); err == nil {
			t.Errorf("Number.ToText accepted invalid format %q", format)
		}
	}
}

func TestNumberToTextFixedFormatKeepsZeroSignless(t *testing.T) {
	got, err := numberToTextValue([]Value{NumberFromInt64(0), TextValue("F2"), TextValue("de-DE")})
	if err != nil { t.Fatal(err) }
	text, _ := got.Text()
	if text != "0,00" { t.Fatalf("got %q, want 0,00", text) }
}

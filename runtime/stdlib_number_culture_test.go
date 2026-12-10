package runtime

import "testing"

func TestNumberFromTextUsesRequestedCulture(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		culture string
		want    string
	}{
		{name: "invariant", text: "1,234.50", culture: "en-US", want: "2469/2"},
		{name: "german", text: "1.234,50", culture: "de-DE", want: "2469/2"},
		{name: "french narrow no-break space", text: "1\u202f234,50", culture: "fr-FR", want: "2469/2"},
		{name: "culture alias normalization", text: "1.234,5e2", culture: "de_DE", want: "2469/2"},
		{name: "scientific notation", text: "-2,5e+2", culture: "de-DE", want: "-250"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value, err := numberFromTextValue([]Value{TextValue(test.text), TextValue(test.culture)})
			if err != nil {
				t.Fatalf("Number.FromText: %v", err)
			}
			number, ok := value.Number()
			if !ok || number.RatString() != test.want {
				t.Fatalf("Number.FromText = %v, want %s", value, test.want)
			}
		})
	}
}

func TestNumberFromTextRejectsCultureMismatchedSeparators(t *testing.T) {
	for _, test := range []struct{ text, culture string }{
		{text: "1,234.50", culture: "de-DE"},
		{text: "1.234,50", culture: "en-US"},
		{text: "12.34,5", culture: "de-DE"},
	} {
		if _, err := numberFromTextValue([]Value{TextValue(test.text), TextValue(test.culture)}); err == nil {
			t.Errorf("Number.FromText(%q, %q) unexpectedly succeeded", test.text, test.culture)
		}
	}
}

func TestNumberFromTextRejectsUnsupportedCulture(t *testing.T) {
	if _, err := numberFromTextValue([]Value{TextValue("1.5"), TextValue("xx-YY")}); err == nil {
		t.Fatal("unsupported culture unexpectedly succeeded")
	}
}

func TestNumberFromTextRejectsNonTextCulture(t *testing.T) {
	if _, err := numberFromTextValue([]Value{TextValue("1.5"), NumberFromInt64(1)}); err == nil {
		t.Fatal("non-text culture unexpectedly succeeded")
	}
}

func TestNumberFromPassesCultureToTextConversion(t *testing.T) {
	value, err := numberFromValue([]Value{TextValue("1.234,50"), TextValue("de-DE")})
	if err != nil {
		t.Fatalf("Number.From: %v", err)
	}
	number, ok := value.Number()
	if !ok || number.RatString() != "2469/2" {
		t.Fatalf("Number.From = %v, want 2469/2", value)
	}
}

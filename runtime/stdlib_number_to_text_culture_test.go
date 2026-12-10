package runtime

import "testing"

func TestNumberToTextUsesCultureDecimalSeparator(t *testing.T) {
	tests := []struct {
		name    string
		number  string
		culture string
		want    string
	}{
		{name: "invariant", number: "1234.5", culture: "iv", want: "1234.5"},
		{name: "en us", number: "1234.5", culture: "en-US", want: "1234.5"},
		{name: "german", number: "1234.5", culture: "de-DE", want: "1234,5"},
		{name: "french", number: "-0.125", culture: "fr-FR", want: "-0,125"},
		{name: "culture alias", number: "1234.5", culture: "de_DE", want: "1234,5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			number, ok := newNumberFromRatString(test.number)
			if !ok {
				t.Fatalf("invalid test number %q", test.number)
			}
			got, err := numberToTextValue([]Value{NumberValue(number), NullValue(), TextValue(test.culture)})
			if err != nil {
				t.Fatalf("Number.ToText: %v", err)
			}
			text, ok := got.Text()
			if !ok || text != test.want {
				t.Fatalf("Number.ToText = %q, want %q", text, test.want)
			}
		})
	}
}

func TestNumberToTextRejectsUnsupportedCulture(t *testing.T) {
	got, err := numberToTextValue([]Value{NumberFromInt64(12), NullValue(), TextValue("xx-YY")})
	if err == nil {
		t.Fatalf("Number.ToText unexpectedly succeeded: %v", got)
	}
}

func TestNumberToTextRejectsNonTextCulture(t *testing.T) {
	if _, err := numberToTextValue([]Value{NumberFromInt64(12), NullValue(), NumberFromInt64(1)}); err == nil {
		t.Fatal("Number.ToText unexpectedly accepted a non-text culture")
	}
}

package runtime

import (
	"testing"
)

func TestParseCultureNumberSupportedGroupingAndDecimalSeparators(t *testing.T) {
	tests := []struct {
		name string
		input string
		decimal rune
		grouping rune
		want string
	}{
		{name: "invariant", input: "1,234.50", decimal: '.', grouping: ',', want: "2469/2"},
		{name: "german", input: "1.234,50", decimal: ',', grouping: '.', want: "2469/2"},
		{name: "french narrow no-break space", input: "1\u202f234,50", decimal: ',', grouping: '\u202f', want: "2469/2"},
		{name: "french no-break space", input: "1\u00a0234,50", decimal: ',', grouping: '\u202f', want: "2469/2"},
		{name: "signed decimal", input: "-0,125", decimal: ',', grouping: '.', want: "-1/8"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseCultureNumber(test.input, test.decimal, test.grouping)
			if err != nil {
				t.Fatalf("parseCultureNumber(%q): %v", test.input, err)
			}
			if got.RatString() != test.want {
				t.Fatalf("parseCultureNumber(%q) = %s, want %s", test.input, got.RatString(), test.want)
			}
		})
	}
}

func TestParseCultureNumberRejectsMalformedGrouping(t *testing.T) {
	tests := []struct {
		input string
		decimal rune
		grouping rune
	}{
		{input: "12,34.5", decimal: '.', grouping: ','},
		{input: "1,23,456.7", decimal: '.', grouping: ','},
		{input: "1.23,4", decimal: ',', grouping: '.'},
		{input: "1..234,5", decimal: ',', grouping: '.'},
		{input: "1.234,5.6", decimal: ',', grouping: '.'},
		{input: "1 234,5", decimal: ',', grouping: '\u202f'},
	}
	for _, test := range tests {
		if _, err := parseCultureNumber(test.input, test.decimal, test.grouping); err == nil {
			t.Errorf("parseCultureNumber(%q) unexpectedly succeeded", test.input)
		}
	}
}

func TestNumberCultureSeparatorsRejectsUnknownCulture(t *testing.T) {
	if _, _, err := numberCultureSeparators("xx-YY"); err == nil {
		t.Fatal("unknown culture should fail explicitly")
	}
	decimal, grouping, err := numberCultureSeparators("de_DE")
	if err != nil {
		t.Fatalf("normalized culture de_DE: %v", err)
	}
	if decimal != ',' || grouping != '.' {
		t.Fatalf("de_DE separators = %q/%q, want comma/dot", decimal, grouping)
	}
}

func TestParseCultureNumberSupportsScientificNotation(t *testing.T) {
	tests := []struct {
		name string
		input string
		decimal rune
		grouping rune
		want string
	}{
		{name: "positive exponent", input: "1.25e3", decimal: '.', grouping: ',', want: "1250"},
		{name: "negative exponent", input: "1.25E-2", decimal: '.', grouping: ',', want: "1/80"},
		{name: "explicit positive exponent", input: "-2,5e+2", decimal: ',', grouping: '.', want: "-250"},
		{name: "localized decimal and grouping", input: "1.234,5e2", decimal: ',', grouping: '.', want: "123450"},
		{name: "french grouping", input: "1\u202f234,5e-1", decimal: ',', grouping: '\u202f', want: "2469/20"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseCultureNumber(test.input, test.decimal, test.grouping)
			if err != nil {
				t.Fatalf("parseCultureNumber(%q): %v", test.input, err)
			}
			if got.RatString() != test.want {
				t.Fatalf("parseCultureNumber(%q) = %s, want %s", test.input, got.RatString(), test.want)
			}
		})
	}
}

func TestParseCultureNumberRejectsMalformedOrExcessiveExponent(t *testing.T) {
	for _, input := range []string{"1e", "1e+", "1e-", "1e2e3", "1e2x", "1e10001", "1e-10001"} {
		if _, err := parseCultureNumber(input, '.', ','); err == nil {
			t.Errorf("parseCultureNumber(%q) unexpectedly succeeded", input)
		}
	}
}

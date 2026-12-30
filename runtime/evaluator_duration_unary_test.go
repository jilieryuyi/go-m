package runtime

import "testing"

func TestEvaluatorUnarySignsOnDurations(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `Duration.ToText(-Duration.FromText("1.02:03:04.5"))`, want: `"-1.02:03:04.5"`},
		{source: `Duration.ToText(+Duration.FromText("1.02:03:04.5"))`, want: `"1.02:03:04.5"`},
		{source: `Duration.ToText(-(-Duration.FromText("0.00:00:01")))`, want: `"0.00:00:01"`},
	}
	for _, test := range tests {
		got, err := evaluateSourceWithStandardLibrary(t, test.source)
		if err != nil { t.Errorf("evaluate %s: %v", test.source, err); continue }
		if actual := got.String(); actual != test.want {
			t.Errorf("Evaluate(%s) = %s, want %s", test.source, actual, test.want)
		}
	}
}

func TestEvaluatorUnarySignsStillRejectNonNumericNonDurationValues(t *testing.T) {
	for _, source := range []string{`-"text"`, `+[true]`} {
		if _, err := evaluateSourceWithStandardLibrary(t, source); err == nil {
			t.Errorf("Evaluate(%s) unexpectedly succeeded", source)
		}
	}
}

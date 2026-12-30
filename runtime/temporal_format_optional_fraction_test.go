package runtime

import "testing"

func TestTemporalOptionalFractionSeparatorSemantics(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name: "zero optional fraction removes unquoted decimal separator",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 0, Minute = 0, Second = 7]), "ss.FFF")`,
			want: "07",
		},
		{
			name: "nonzero optional fraction retains decimal separator",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 0, Minute = 0, Second = 7.12]), "ss.FFF")`,
			want: "07.12",
		},
		{
			name: "quoted decimal separator remains literal when fraction is zero",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 0, Minute = 0, Second = 7]), "ss'.'FFF")`,
			want: "07.",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := evaluateSourceWithStandardLibrary(t, test.source)
			if err != nil {
				t.Fatalf("evaluate %s: %v", test.source, err)
			}
			actual, ok := got.Text()
			if !ok || actual != test.want {
				t.Fatalf("Evaluate(%s) = %q; want %q", test.source, actual, test.want)
			}
		})
	}
}

package runtime

import "testing"

func TestTemporalLocalizedStandardFormatSpecifiers(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{
			name: "English short date",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6]), "d", "en-US")`,
			want: "3/1/2024",
		},
		{
			name: "English long date",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6]), "D", "en-US")`,
			want: "Friday, March 1, 2024",
		},
		{
			name: "German long date",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6]), "D", "de-DE")`,
			want: "Freitag, 1. März 2024",
		},
		{
			name: "French long date",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6]), "D", "fr-FR")`,
			want: "vendredi 1 mars 2024",
		},
		{
			name: "English general date and time",
			source: `DateTime.ToText(DateTime.FromRecord([Year = 2024, Month = 3, Day = 1, Hour = 13, Minute = 5, Second = 6]), "g", "en-US")`,
			want: "3/1/2024 1:05 PM",
		},
		{
			name: "German short time",
			source: `Time.ToText(Time.FromRecord([Hour = 13, Minute = 5, Second = 6]), "t", "de-DE")`,
			want: "13:05",
		},
		{
			name: "English long time",
			source: `Time.ToText(Time.FromRecord([Hour = 13, Minute = 5, Second = 6]), "T", "en-US")`,
			want: "1:05:06 PM",
		},
		{
			name: "French month and year",
			source: `Date.ToText(Date.FromRecord([Year = 2024, Month = 3, Day = 1]), "Y", "fr-FR")`,
			want: "mars 2024",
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

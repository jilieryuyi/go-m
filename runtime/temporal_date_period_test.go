package runtime

import "testing"

func TestDatePeriodBoundaries(t *testing.T) {
	date, err := ParseDateText("2024-02-29", "invariant")
	if err != nil { t.Fatal(err) }
	input := mustTemporalValue(t, date)
	tests := []struct{name, want string}{
		{"StartOfMonth", "2024-02-01"},
		{"EndOfMonth", "2024-02-29"},
		{"StartOfYear", "2024-01-01"},
		{"EndOfYear", "2024-12-31"},
	}
	for _, test := range tests {
		result := callDateFunction(t, test.name, input)
		got, ok := result.Temporal()
		if result.Kind() == KindError || !ok || got.String() != test.want {
			t.Errorf("Date.%s = %s, want %s", test.name, result, test.want)
		}
	}
}

func TestDateWeekNumbersRespectWeekStart(t *testing.T) {
	tests := []struct{date, fn string; firstDay, want int64}{
		{"2025-01-01", "WeekOfYear", 0, 1},
		{"2025-01-04", "WeekOfYear", 0, 1},
		{"2025-01-05", "WeekOfYear", 0, 2},
		{"2025-01-01", "WeekOfYear", 1, 1},
		{"2025-01-05", "WeekOfYear", 1, 1},
		{"2025-02-01", "WeekOfMonth", 0, 1},
		{"2025-02-02", "WeekOfMonth", 0, 2},
		{"2025-02-03", "WeekOfMonth", 1, 1},
	}
	for _, test := range tests {
		date, err := ParseDateText(test.date, "invariant")
		if err != nil { t.Fatal(err) }
		result := callDateFunction(t, test.fn, mustTemporalValue(t, date), NumberFromInt64(test.firstDay))
		n, ok := result.Number()
		if result.Kind() == KindError || !ok || !n.IsInt64() || n.Num().Int64() != test.want {
			t.Errorf("Date.%s(%s, %d) = %s, want %d", test.fn, test.date, test.firstDay, result, test.want)
		}
	}
}

func TestDateAddQuartersClampsAtMonthEnd(t *testing.T) {
	date, err := ParseDateText("2024-02-29", "invariant")
	if err != nil { t.Fatal(err) }
	result := callDateFunction(t, "AddQuarters", mustTemporalValue(t, date), NumberFromInt64(4))
	got, ok := result.Temporal()
	if result.Kind() == KindError || !ok || got.String() != "2025-02-28" {
		t.Fatalf("Date.AddQuarters = %s, want 2025-02-28", result)
	}
	result = callDateFunction(t, "AddQuarters", mustTemporalValue(t, date), NumberFromInt64(-1))
	got, ok = result.Temporal()
	if result.Kind() == KindError || !ok || got.String() != "2023-11-29" {
		t.Fatalf("Date.AddQuarters negative = %s, want 2023-11-29", result)
	}
	if result := callDateFunction(t, "AddQuarters", mustTemporalValue(t, date), NumberValue(newRatSeconds("1.5"))); result.Kind() != KindError {
		t.Fatalf("Date.AddQuarters accepted fractional quarters: %s", result)
	}
}

package runtime

import "testing"

func TestStandardLibraryListSearchAndSetOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Contains({1, 2, 3}, 2)`, "true"},
		{`List.Contains({[a = 1]}, [a = 1])`, "true"},
		{`List.Contains({1, 2, 3}, 9)`, "false"},
		{`List.PositionOf({4, 7, 7, 9}, 7)`, "1"},
		{`List.PositionOf({4, 7, 9}, 8)`, "-1"},
		{`List.Distinct({1, 2, 1, 3, 2})`, "{1, 2, 3}"},
		{`List.Distinct({[a = 1], [a = 1], [a = 2]})`, "{[a = 1], [a = 2]}"},
		{`List.RemoveNulls({null, 1, null, 2})`, "{1, 2}"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregates(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Sum({1, 2, 3})`, "6"},
		{`List.Sum({1/2, null, 1/4})`, "3/4"},
		{`List.Sum({})`, "0"},
		{`List.Average({1, 2, 3})`, "2"},
		{`List.Average({1/2, null, 1})`, "3/4"},
		{`List.Average({null, null})`, "null"},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListNumericAggregatesRejectNonNumbers(t *testing.T) {
	for _, source := range []string{`List.Sum({1, "x"})`, `List.Average({true})`} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected type error", source)
		}
	}
}

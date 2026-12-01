package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func materializedListString(t *testing.T, value Value) string {
	t.Helper()
	if value.Kind() != KindList {
		return value.String()
	}
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("materialize list: %v", err)
	}
	return ListValue(items...).String()
}

func TestStandardLibraryListRepeatAndZip(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.Repeat("x", 3)`, `{"x", "x", "x"}`},
		{`List.Repeat(null, 2)`, `{null, null}`},
		{`List.Repeat(1, 0)`, `{}`},
		{`List.Zip({{1, 2, 3}, {"a", "b"}})`, `{{1, "a"}, {2, "b"}}`},
		{`List.Zip({{1, 2}, {"a", "b"}, {true, false, true}})`, `{{1, "a", true}, {2, "b", false}}`},
		{`List.Zip({{}, {1, 2}})`, `{}`},
		{`List.Zip({})`, `{}`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		got := value.String()
		if test.source == `List.Zip({{1, 2, 3}, {"a", "b"}})` || test.source == `List.Zip({{1, 2}, {"a", "b"}, {true, false, true}})` || test.source == `List.Zip({{}, {1, 2}})` {
			got = materializedListString(t, value)
		}
		if got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListRepeatAndZipRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.Repeat(1, -1)`,
		`List.Repeat(1, 1/2)`,
		`List.Repeat(1, 10000001)`,
		`List.Zip({{1}, 2})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		value, err := NewEvaluator().Evaluate(program.Expression, environment)
		if err == nil && value.Kind() == KindList {
			_, err = value.ListWithContext(NewEvaluationContext())
		}
		if err == nil { t.Errorf("%s: expected argument error", source) }
	}
}

func TestStandardListCountLimit(t *testing.T) {
	if _, err := standardListCount(NumberFromInt64(maxStandardListSize), "count"); err != nil {
		t.Fatalf("limit should be accepted: %v", err)
	}
	if _, err := standardListCount(NumberFromInt64(maxStandardListSize+1), "count"); err == nil {
		t.Fatal("expected allocation limit error")
	}
}

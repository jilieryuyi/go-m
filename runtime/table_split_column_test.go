package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableSplitColumn(t *testing.T) {
	tests := []struct{ source, want string }{
		{ `Table.ToRows(Table.SplitColumn(Table.FromRows({{"Ada,42"}, {"Lin,35"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"name", "age"}))`, `{{"Ada", "42"}, {"Lin", "35"}}` },
		{ `Table.ToRows(Table.SplitColumn(Table.FromRows({{"a|b|c"}}, {"raw"}), "raw", Splitter.SplitByDelimiter("|"), {"left", "right"}, null, ExtraValues.List))`, `{{"a", {"b", "c"}}}` },
		{ `Table.ToRows(Table.SplitColumn(Table.FromRows({{"a"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"left", "right"}, "missing"))`, `{{"a", "missing"}}` },
		{ `Table.ToRows(Table.SplitColumn(Table.FromRows({{"""a,b"",c"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"first", "second"}))`, `{{"a,b", "c"}}` },
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableSplitColumnIsLazyAndRepeatable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.SplitColumn(Table.FromRows({{"a,b"}, {"c,d"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"x", "y"})`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v", value.Kind()) }
	if table.Plan().Operation != "SplitColumn" { t.Fatalf("plan = %#v", table.Plan()) }
	for i := 0; i < 2; i++ {
		got, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if len(got) != 2 { t.Fatalf("pass %d rows = %d", i, len(got)) }
	}
}

func TestStandardLibraryTableSplitColumnRejectsInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.SplitColumn(Table.FromRows({{"a,b"}}, {"raw"}), "missing", Splitter.SplitByDelimiter(","))`,
		`Table.SplitColumn(Table.FromRows({{"a,b"}}, {"raw"}), "raw", 1)`,
		`Table.SplitColumn(Table.FromRows({{"a,b"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"x", "x"})`,
		`Table.SplitColumn(Table.FromRows({{"a,b,c"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"x", "y"})`,
		`Table.SplitColumn(Table.FromRows({{"a,b"}}, {"raw"}), "raw", Splitter.SplitByDelimiter(","), {"x", "y"}, null, 99)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

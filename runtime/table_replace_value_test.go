package runtime

import (
	"testing"
	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableReplaceValue(t *testing.T) {
	cases := []struct{ source, want string }{
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{1, "a"}, {2, "a"}}, {"id", "name"}), 1, 9, Replacer.ReplaceValue, {"id"}))`, `{{9, "a"}, {2, "a"}}` },
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{"abc"}, {"cab"}}, {"name"}), "a", "x", Replacer.ReplaceText, "name"))`, `{{"xbc"}, {"cxb"}}` },
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{1, 2}}, {"a", "b"}), 1, 8, (current, old, new) => if current = old then new else current, {"a"}))`, `{{8, 2}}` },
	}
	for _, tc := range cases {
		got := evalWithStandardLibrary(t, tc.source).String()
		if got != tc.want { t.Errorf("%s = %s, want %s", tc.source, got, tc.want) }
	}
}

func TestStandardLibraryTableReplaceValueLazyRepeatableAndPlan(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReplaceValue(Table.FromRows({{1}, {1}}, {"id"}), 1, 2, Replacer.ReplaceValue, "id")`)
	table, ok := value.Table()
	if !ok { t.Fatalf("expected table") }
	if table.Plan().Operation != "ReplaceValue" { t.Fatalf("plan operation = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		first, _ := rows[0].Field("id")
		if first.String() != "2" { t.Fatalf("pass %d: got %s", pass, first.String()) }
	}
}

func TestStandardLibraryTableReplaceValueRejectsInvalidColumnsAndReplacer(t *testing.T) {
	for _, source := range []string{
		`Table.ReplaceValue(Table.FromRows({{1}}, {"id"}), 1, 2, Replacer.ReplaceValue, "missing")`,
		`Table.ReplaceValue(Table.FromRows({{1}}, {"id"}), 1, 2, 1, "id")`,
		`Table.ReplaceValue(Table.FromRows({{1}}, {"id"}), 1, 2, Replacer.ReplaceValue, {"id", "id"})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}

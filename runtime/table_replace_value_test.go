package runtime

import (
	"testing"
	"errors"
	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableReplaceValue(t *testing.T) {
	cases := []struct{ source, want string }{
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{1, "a"}, {2, "a"}}, {"id", "name"}), 1, 9, Replacer.ReplaceValue, {"id"}))`, `{{9, "a"}, {2, "a"}}` },
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{"abc"}, {"cab"}}, {"name"}), "a", "x", Replacer.ReplaceText, "name"))`, `{{"xbc"}, {"cxb"}}` },
		{ `Table.ToRows(Table.ReplaceValue(Table.FromRows({{1, 2}}, {"a", "b"}), 1, 8, (current, old, new) => if current = old then new else current, {"a"}))`, `{{8, 2}}` },
	}
	for _, tc := range cases {
		got := evalToString(t, tc.source)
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

func TestTableReplaceValueClosureCallbackPromotesMError(t *testing.T) {
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("CallbackResult", ErrorValue("replace callback failed", NullValue())); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.ReplaceValue(Table.FromRows({{1}}, {"id"}), 1, 2, (current, old, new) => CallbackResult, "id")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	table, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", value.Kind())
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err == nil {
		t.Fatalf("Next = (ok=%v, err=%v), want propagated M callback error", ok, err)
	} else {
		var mErr *MError
		if !errors.As(err, &mErr) {
			t.Fatalf("error = %T %v, want *MError", err, err)
		}
	}
}

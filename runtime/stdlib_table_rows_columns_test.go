package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableRowsAndColumnsRoundTrip(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{ `Table.ToRows(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}` },
		{ `Table.ToColumns(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}))`, `{{1, 2}, {"a", "b"}}` },
		{ `Table.ToRows(Table.FromColumns({{1, 2}, {"a", "b"}}, {"id", "name"}))`, `{{1, "a"}, {2, "b"}}` },
		{ `Table.ToColumns(Table.FromColumns({{1, 2}, {"a", "b"}}, {"id", "name"}))`, `{{1, 2}, {"a", "b"}}` },
		{ `Table.ToRows(Table.FromRows({{1}, {2}}))`, `{{1}, {2}}` },
		{ `Table.ToColumns(Table.FromRows({{1}, {2}}))`, `{{1, 2}}` },
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableFromColumnsPadsUnequalLists(t *testing.T) {
	got := evalWithStandardLibrary(t, `Table.ToRows(Table.FromColumns({{1, 2, 3}, {"a"}}, {"id", "name"}))`).String()
	want := `{{1, "a"}, {2, null}, {3, null}}`
	if got != want { t.Fatalf("ragged columns = %s, want %s", got, want) }
}

func TestStandardLibraryTableRowColumnConversionsEmptyShapes(t *testing.T) {
	tests := []struct { source, want string }{
		{`Table.ToRows(Table.FromRows({}))`, `{}`},
		{`Table.ToColumns(Table.FromRows({}))`, `{}`},
		{`Table.ToRows(Table.FromColumns({}))`, `{}`},
		{`Table.ToColumns(Table.FromColumns({}))`, `{}`},
		{`Table.ToRows(Table.FromColumns({{}, {}}))`, `{}`},
		{`Table.ToColumns(Table.FromColumns({{}, {}}))`, `{{}, {}}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableRowsAndColumnsRejectInvalidShapes(t *testing.T) {
	for _, source := range []string{
		`Table.FromRows("not rows")`,
		`Table.FromRows({1})`,
		`Table.FromRows({{1}, {1, 2}})`,
		`Table.FromRows({{1, 2}}, {"onlyOne"})`,
		`Table.FromRows({{1}}, {"x", "x"})`,
		`Table.FromColumns({{1}, 2})`,
		`Table.FromColumns({{1}, {"a"}}, {"x"})`,
		`Table.FromColumns({{1}}, "not a schema")`,
		`Table.ToRows({})`,
		`Table.ToColumns({})`,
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

package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableSelectColumnsMissingFieldModes(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {"name", "id"}))`, `{"name", "id"}`},
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.Ignore))`, `{"id"}`},
		{`Table.ToRows(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull))`, `{{null, 1}}`},
		{`Table.ColumnNames(Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing"}, MissingField.UseNull))`, `{"missing"}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableSelectColumnsMissingFieldIsLazyAndRepeatable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.SelectColumns(Table.FromRows({{1}, {2}}, {"id"}), {"missing", "id"}, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("expected table, got %v", value.Kind())
	}
	if got := table.Plan().Operation; got != "SelectColumns" {
		t.Fatalf("plan operation = %q", got)
	}
	for pass := 0; pass < 2; pass++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 {
			t.Fatalf("pass %d rows = %d, want 2", pass, len(rows))
		}
		first, found := rows[0].Field("missing")
		if !found || first.Kind() != KindNull {
			t.Fatalf("pass %d synthesized value = %v, found=%v", pass, first, found)
		}
	}
}

func TestStandardLibraryTableSelectColumnsRejectsInvalidRequests(t *testing.T) {
	for _, source := range []string{
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"missing"})`,
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"id", "id"})`,
		`Table.SelectColumns(Table.FromRows({{1}}, {"id"}), {"id"}, 99)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

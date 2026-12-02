package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableReorderColumns(t *testing.T) {
	tests := []struct{ source, want string }{
		{ `Table.ColumnNames(Table.ReorderColumns(Table.FromRows({{1, "a", true}}, {"id", "name", "active"}), {"active", "id"}))`, `{"active", "id", "name"}` },
		{ `Table.ToRows(Table.ReorderColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {"name", "id"}))`, `{{"a", 1}}` },
		{ `Table.ColumnNames(Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.Ignore))`, `{"id"}` },
		{ `Table.ToRows(Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull))`, `{{null, 1}}` },
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableReorderColumnsIsLazyAndRepeatable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReorderColumns(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}), {"name", "id"})`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v", value.Kind()) }
	if table.Plan().Operation != "ReorderColumns" { t.Fatalf("plan = %#v", table.Plan()) }
	for i := 0; i < 2; i++ {
		rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if len(rows) != 2 { t.Fatalf("pass %d rows = %d", i, len(rows)) }
		fields, err := rows[0].FieldsWithContext(NewEvaluationContext())
		if err != nil { t.Fatal(err) }
		if len(fields) != 2 || fields[0].Name != "name" || fields[1].Name != "id" {
			t.Fatalf("pass %d fields = %#v", i, fields)
		}
	}
}

func TestStandardLibraryTableReorderColumnsRejectsInvalidInputs(t *testing.T) {
	for _, source := range []string{
		`Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing"})`,
		`Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"id", "id"})`,
		`Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"id"}, 99)`,
		`Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), 1)`,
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

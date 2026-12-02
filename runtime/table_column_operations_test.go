package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableColumnOperations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {{"id", "key"}}))`, `{"key", "name"}`},
		{`Table.ToRows(Table.RenameColumns(Table.FromRows({{1, "a"}}, {"id", "name"}), {{"id", "key"}}))`, `{{1, "a"}}`},
		{`Table.ColumnNames(Table.RemoveColumns(Table.FromRows({{1, "a", true}}, {"id", "name", "active"}), {"name"}))`, `{"id", "active"}`},
		{`Table.ToRows(Table.RemoveColumns(Table.FromRows({{1, "a", true}}, {"id", "name", "active"}), {"name"}))`, `{{1, true}}`},
		{`Table.ColumnNames(Table.DuplicateColumn(Table.FromRows({{1, "a"}}, {"id", "name"}), "id", "id_copy"))`, `{"id", "name", "id_copy"}`},
		{`Table.ToRows(Table.DuplicateColumn(Table.FromRows({{1, "a"}}, {"id", "name"}), "name", "copy"))`, `{{1, "a", "a"}}`},
		{`Table.ColumnNames(Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"missing", "new"}}, MissingField.Ignore))`, `{"id"}`},
		{`Table.ColumnNames(Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"missing"}, MissingField.Ignore))`, `{"id"}`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableColumnOperationsAreLazyAndRepeatable(t *testing.T) {
	sources := []string{
		`Table.RenameColumns(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}), {{"name", "label"}})`,
		`Table.RemoveColumns(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}), {"name"})`,
		`Table.DuplicateColumn(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"}), "name", "copy")`,
	}
	wantPlans := []string{"RenameColumns", "RemoveColumns", "DuplicateColumn"}
	for i, source := range sources {
		value := evalWithStandardLibrary(t, source)
		table, ok := value.Table()
		if !ok { t.Fatalf("%s returned %v", source, value.Kind()) }
		if plan := table.Plan().Operation; plan != wantPlans[i] { t.Errorf("%s plan = %q", source, plan) }
		for pass := 0; pass < 2; pass++ {
			rows, err := table.ToRecords().ListWithContext(NewEvaluationContext())
			if err != nil { t.Fatal(err) }
			if len(rows) != 2 { t.Fatalf("%s pass %d rows = %d", source, pass, len(rows)) }
		}
	}
}

func TestStandardLibraryTableColumnOperationsRejectInvalidInputs(t *testing.T) {
	sources := []string{
		`Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"missing", "new"}})`,
		`Table.RenameColumns(Table.FromRows({{1}}, {"id"}), {{"id", "x"}, {"id", "y"}})`,
		`Table.RenameColumns(Table.FromRows({{1, 2}}, {"id", "other"}), {{"id", "other"}})`,
		`Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"missing"})`,
		`Table.RemoveColumns(Table.FromRows({{1}}, {"id"}), {"id", "id"})`,
		`Table.DuplicateColumn(Table.FromRows({{1}}, {"id"}), "missing", "copy")`,
		`Table.DuplicateColumn(Table.FromRows({{1}}, {"id"}), "id", "id")`,
	}
	for _, source := range sources {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

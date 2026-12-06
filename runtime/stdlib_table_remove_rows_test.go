package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableRemoveRows(t *testing.T) {
	tests := []struct {
		source string
		want string
	}{
		{ `Table.ToRecords(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2], [id = 3]}), 1))`, `{[id = 1], [id = 3]}` },
		{ `Table.ToRecords(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2], [id = 3]}), 1, 2))`, `{[id = 1]}` },
		{ `Table.ToRecords(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2]}), 0, 0))`, `{[id = 1], [id = 2]}` },
		{ `Table.ToRecords(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2]}), 9, 2))`, `{[id = 1], [id = 2]}` },
		{ `Table.ToRecords(Table.RemoveRows(Table.FromRecords({[id = 1], [id = 2]}), 9, 0))`, `{[id = 1], [id = 2]}` },
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestTableRemoveRowsPreservesSchemaAndSource(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "note", Optional: true}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		},
	)
	if err != nil { t.Fatal(err) }
	result, err := source.RemoveRows(NewEvaluationContext(), 0, 1)
	if err != nil { t.Fatal(err) }
	if source.RowCount() != 2 || result.RowCount() != 1 { t.Fatalf("source/result rows = %d/%d", source.RowCount(), result.RowCount()) }
	if len(result.Columns()) != 2 || !result.Columns()[1].Optional { t.Fatalf("schema metadata lost: %#v", result.Columns()) }
	if result.Plan().Operation != "RemoveRows" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	if got := result.Rows()[0].String(); got != "[id = 2, note = null]" { t.Fatalf("remaining row = %s", got) }
}

func TestStandardLibraryTableRemoveRowsRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Table.RemoveRows(Table.FromRecords({[id = 1]}), -1)`,
		`Table.RemoveRows(Table.FromRecords({[id = 1]}), 0, -1)`,
		`Table.RemoveRows(Table.FromRecords({[id = 1]}), "0")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected argument error", source)
		}
	}
}

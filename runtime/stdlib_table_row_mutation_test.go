package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableInsertRowsAndReplaceRows(t *testing.T) {
	tests := []struct{ source, want string }{
		{
			source: `Table.ToRecords(Table.InsertRows(Table.FromRecords({[id = 1], [id = 2]}), 1, {[id = 7], [id = 8]}))`,
			want: `{[id = 1], [id = 7], [id = 8], [id = 2]}`,
		},
		{
			source: `Table.ToRecords(Table.InsertRows(Table.FromRecords({[id = 1], [id = 2]}), 2, {[id = 3]}))`,
			want: `{[id = 1], [id = 2], [id = 3]}`,
		},
		{
			source: `Table.ToRecords(Table.ReplaceRows(Table.FromRecords({[id = 1], [id = 2], [id = 3], [id = 4]}), 1, 2, {[id = 8], [id = 9], [id = 10]}))`,
			want: `{[id = 1], [id = 8], [id = 9], [id = 10], [id = 4]}`,
		},
		{
			source: `Table.ToRecords(Table.ReplaceRows(Table.FromRecords({[id = 1], [id = 2]}), 1, 9, {}))`,
			want: `{[id = 1]}`,
		},
		{
			source: `Table.ToRecords(Table.ReplaceRows(Table.FromRecords({[id = 1], [id = 2]}), 1, 0, {[id = 3]}))`,
			want: `{[id = 1], [id = 3], [id = 2]}`,
		},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableRowMutationRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Table.InsertRows(Table.FromRecords({[id = 1]}), -1, {[id = 2]})`,
		`Table.InsertRows(Table.FromRecords({[id = 1]}), 2, {[id = 2]})`,
		`Table.InsertRows(Table.FromRecords({[id = 1]}), 0, {[other = 2]})`,
		`Table.ReplaceRows(Table.FromRecords({[id = 1]}), 0, -1, {})`,
		`Table.ReplaceRows(Table.FromRecords({[id = 1]}), 2, 1, {})`,
		`Table.ReplaceRows(Table.FromRecords({[id = 1]}), 0, 1, {[id = 2, extra = 3]})`,
		`Table.InsertRows(Table.FromRecords({[id = 1]}), 0, {1})`,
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
			t.Errorf("%s: expected argument error", source)
		}
	}
}

func TestTableRowMutationPreservesSchemaAndSource(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "note", Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	inserted, err := source.InsertRows(NewEvaluationContext(), 1, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := inserted.Plan().Operation; got != "InsertRows" {
		t.Fatalf("plan operation = %q, want InsertRows", got)
	}
	if len(inserted.Columns()) != 2 || !inserted.Columns()[1].Optional {
		t.Fatalf("inserted schema did not preserve optional metadata: %#v", inserted.Columns())
	}
	if source.RowCount() != 1 || inserted.RowCount() != 2 {
		t.Fatalf("source/result row counts = %d/%d", source.RowCount(), inserted.RowCount())
	}
	replaced, err := inserted.ReplaceRows(NewEvaluationContext(), 0, 1, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := replaced.Rows()[0].String(); got != `[id = 9, note = null]` {
		t.Fatalf("replacement row = %s", got)
	}
}

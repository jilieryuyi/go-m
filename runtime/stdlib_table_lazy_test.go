package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibrarySchemaTransformsRemainLazy(t *testing.T) {
	cases := []struct {
		name string
		expression string
		wantColumns []string
	}{
		{name:"select", expression:`Table.SelectColumns(source, {"id"})`, wantColumns:[]string{"id"}},
		{name:"remove", expression:`Table.RemoveColumns(source, {"label"})`, wantColumns:[]string{"id"}},
		{name:"rename", expression:`Table.RenameColumns(source, {{"id", "key"}})`, wantColumns:[]string{"key", "label"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			opened := 0
			rows := []Value{mustRecord(t,
				RecordField{Name:"id", Value:NumberFromInt64(7)},
				RecordField{Name:"label", Value:TextValue("seven")},
			)}
			source, err := NewLazyTable([]TableColumn{{Name:"id"}, {Name:"label"}}, func() (TableRowIterator, error) {
				opened++
				return &sliceTableIterator{rows:rows}, nil
			})
			if err != nil { t.Fatal(err) }
			environment := NewEnvironment(nil)
			if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
			if err := environment.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
			program, diagnostics := parser.Parse(test.expression)
			if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
			value, err := NewEvaluator().Evaluate(program.Expression, environment)
			if err != nil { t.Fatal(err) }
			result, ok := value.Table()
			if !ok { t.Fatalf("result kind = %v", value.Kind()) }
			if opened != 0 { t.Fatalf("schema transform opened source during planning: %d", opened) }
			if got := result.ColumnNames(); len(got) != len(test.wantColumns) {
				t.Fatalf("columns = %v, want %v", got, test.wantColumns)
			} else {
				for i := range got { if got[i] != test.wantColumns[i] { t.Fatalf("columns = %v, want %v", got, test.wantColumns) } }
			}
			materialized, err := result.Materialize(NewEvaluationContext(), 0)
			if err != nil { t.Fatal(err) }
			if materialized.RowCount() != 1 { t.Fatalf("materialized rows = %d", materialized.RowCount()) }
			if opened != 1 { t.Fatalf("source opened %d times, want 1", opened) }
		})
	}
}


func TestStandardLibraryTableFromRecordsConsumesDynamicListsLazily(t *testing.T) {
	cases := []struct{ expression, want string }{
		{`Table.RowCount(Table.FromRecords(List.Transform({1, 2, 3}, each [id = _])))`, "3"},
		{`Table.ColumnNames(Table.FromRecords(List.Transform({1, 2}, each [id = _])))`, `{"id"}`},
		{`Table.RowCount(Table.SelectRows(Table.FromRecords(List.Transform({1, 2, 3, 4}, each [id = _])), each [id] > 2))`, "2"},
		{`Table.RowCount(Table.FromRecords({[id = 1], [other = 2]}, {"id"}, MissingField.UseNull))`, "2"},
		{`Table.ColumnNames(Table.FromRecords({[id = 1, ignored = 2]}, {"id"}))`, `{"id"}`},
		{`Table.ColumnNames(Table.FromRecords({[id = 1]}, type table [id = number, label = nullable text], MissingField.UseNull))`, `{"id", "label"}`},
		{`Table.ToRecords(Table.FromRecords({[id = 1]}, type table [id = number, label = nullable text], MissingField.UseNull))`, `{[id = 1, label = null]}`},
	}
	for _, test := range cases {
		program, diagnostics := parser.Parse(test.expression)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", test.expression, diagnostics) }
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
		value, err := NewEvaluator().Evaluate(program.Expression, environment)
		if err != nil { t.Fatalf("%s: %v", test.expression, err) }
		if got := value.String(); got != test.want { t.Errorf("%s = %s, want %s", test.expression, got, test.want) }
	}
}

func TestStandardLibraryTableFromRecordsTypedSchemaRejectsInvalidValues(t *testing.T) {
	expression := `Table.RowCount(Table.FromRecords({[id = "not-a-number"]}, type table [id = number]))`
	program, diagnostics := parser.Parse(expression)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
		t.Fatal("expected typed Table.FromRecords value validation error")
	}
}

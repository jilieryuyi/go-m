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

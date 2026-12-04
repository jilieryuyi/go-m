package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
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

func TestTableSelectAndRenamePreserveNestedNullableOptionalSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nestedRecord := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
		{Name: "rank", Type: number, Optional: true},
	}}
	nullableRecord := semantic.NullableType(nestedRecord)
	columns := []TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "profile", TypeName: nullableRecord.String(), Type: &nullableRecord, Optional: true},
	}
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "profile", Value: NullValue()},
	)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable(columns, []Value{row})
	if err != nil {
		t.Fatalf("construct source table: %v", err)
	}

	selectedValue, err := tableSelectColumns([]Value{
		TableValue(source), ListValue(TextValue("profile"), TextValue("id")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("select columns: %v", err)
	}
	selected, ok := selectedValue.Table()
	if !ok {
		t.Fatalf("selected value kind = %v", selectedValue.Kind())
	}
	assertColumn := func(columns []TableColumn, index int, name, typeName string, optional bool) {
		t.Helper()
		if index >= len(columns) {
			t.Fatalf("missing schema column %d in %#v", index, columns)
		}
		column := columns[index]
		if column.Name != name || column.TypeName != typeName || column.Type == nil || column.Type.String() != typeName || column.Optional != optional {
			t.Fatalf("column %d = %#v; want name=%q type=%q optional=%t", index, column, name, typeName, optional)
		}
	}
	if got := selected.Columns(); len(got) != 2 {
		t.Fatalf("selected schema = %#v", got)
	} else {
		assertColumn(got, 0, "profile", nullableRecord.String(), true)
		assertColumn(got, 1, "id", "number", false)
	}

	renamedValue, err := tableRenameColumns([]Value{
		selectedValue,
		ListValue(ListValue(TextValue("profile"), TextValue("details"))),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("rename selected column: %v", err)
	}
	renamed, ok := renamedValue.Table()
	if !ok {
		t.Fatalf("renamed value kind = %v", renamedValue.Kind())
	}
	if got := renamed.Columns(); len(got) != 2 {
		t.Fatalf("renamed schema = %#v", got)
	} else {
		assertColumn(got, 0, "details", nullableRecord.String(), true)
		assertColumn(got, 1, "id", "number", false)
	}

	materialized, err := renamed.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize renamed projection: %v", err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("materialized row count = %d, want 1", materialized.RowCount())
	}
	value, found, err := materialized.rows[0].FieldWithContext("details", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("renamed nullable value = %v found=%t err=%v", value, found, err)
	}
}

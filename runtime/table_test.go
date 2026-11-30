package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func mustRecord(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	return value
}

func TestTableSchemaAndRowOperations(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "name", Value: TextValue("c")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: TextValue("b")}),
	}
	table, err := TableFromRecords(rows)
	if err != nil { t.Fatal(err) }
	if table.RowCount() != 3 { t.Fatalf("row count = %d", table.RowCount()) }
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "id" || got[1] != "name" {
		t.Fatalf("column names = %v", got)
	}
	sorted, err := table.Sort("id", false)
	if err != nil { t.Fatal(err) }
	first, _, _ := sorted.rows[0].FieldWithContext("id", NewEvaluationContext())
	if first.String() != "1" { t.Fatalf("first sorted id = %s", first) }

	filtered, err := table.SelectRows(NewEvaluationContext(), FunctionValue(&NativeFunction{
		Name: "KeepLarge", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, _, err := args[0].FieldWithContext("id", NewEvaluationContext())
			if err != nil { return Value{}, err }
			number, _ := id.Number()
			return LogicalValue(number.Int64() >= 2), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	if filtered.RowCount() != 2 { t.Fatalf("filtered rows = %d", filtered.RowCount()) }

	added, err := table.AddColumn(NewEvaluationContext(), "double", FunctionValue(&NativeFunction{
		Name: "Double", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func(args []Value) (Value, error) {
			id, _, err := args[0].FieldWithContext("id", NewEvaluationContext())
			if err != nil { return Value{}, err }
			number, _ := id.Number()
			return NumberValue(number.Mul(number, number)), nil
		},
	}))
	if err != nil { t.Fatal(err) }
	if got := added.ColumnNames(); len(got) != 3 || got[2] != "double" { t.Fatalf("added columns = %v", got) }
	if table.RowCount() != 3 || len(table.ColumnNames()) != 2 { t.Fatal("table mutation leaked into source snapshot") }
}

func TestTableRejectsInvalidSchemasAndRows(t *testing.T) {
	if _, err := NewTable([]TableColumn{{Name: "x"}, {Name: "x"}}, nil); err == nil {
		t.Fatal("expected duplicate column rejection")
	}
	row := mustRecord(t, RecordField{Name: "other", Value: NumberFromInt64(1)})
	if _, err := NewTable([]TableColumn{{Name: "x"}}, []Value{row}); err == nil {
		t.Fatal("expected unknown row column rejection")
	}
	if _, err := NewTable([]TableColumn{{Name: "x"}}, []Value{mustRecord(t)}); err == nil {
		t.Fatal("expected missing required column rejection")
	}
}

func TestTableStandardLibraryIntegration(t *testing.T) {
	rows := ListValue(
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "name", Value: TextValue("c")}),
	)
	table, err := TableFromRecords(func() []Value { values, _ := rows.List(); return values }())
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(table)); err != nil { t.Fatal(err) }

	evaluate := func(source string) Value {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		value, err := NewEvaluator().Evaluate(program.Expression, env)
		if err != nil { t.Fatalf("evaluate %q: %v", source, err) }
		return value
	}
	if got := evaluate("Table.RowCount(source)").String(); got != "3" { t.Fatalf("RowCount = %s", got) }
	if got := evaluate("Table.ColumnNames(source)").String(); got != "{\"id\", \"name\"}" { t.Fatalf("ColumnNames = %s", got) }
	if got := evaluate("Table.RowCount(Table.SelectRows(source, each [id] > 1))").String(); got != "2" { t.Fatalf("SelectRows count = %s", got) }
	if got := evaluate("Table.RowCount(Table.AddColumn(source, \"double\", each [id] * 2))").String(); got != "3" { t.Fatalf("AddColumn count = %s", got) }
	if got := evaluate("Table.RowCount(Table.Sort(source, \"id\", true))").String(); got != "3" { t.Fatalf("Sort count = %s", got) }
}

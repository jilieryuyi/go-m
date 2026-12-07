package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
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

func TestStandardLibraryTableReorderColumnsUseNullMarksSynthesizedColumnOptional(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull)`)
	table, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v", value.Kind()) }
	columns := table.Columns()
	if len(columns) != 2 { t.Fatalf("columns = %#v", columns) }
	if columns[0].Name != "missing" || !columns[0].Optional {
		t.Fatalf("synthesized column metadata = %#v; want Optional=true", columns[0])
	}
	if columns[0].Type == nil || columns[0].Type.Kind != semantic.TypeAny || columns[0].TypeName != "any" {
		t.Fatalf("synthesized column type = %#v; want structural any type", columns[0])
	}
	if columns[1].Name != "id" || columns[1].Optional {
		t.Fatalf("existing column metadata changed: %#v", columns[1])
	}
	schemaValue := evalWithStandardLibrary(t, `Table.Schema(Table.ReorderColumns(Table.FromRows({{1}}, {"id"}), {"missing", "id"}, MissingField.UseNull))`)
	schema, ok := schemaValue.Table()
	if !ok { t.Fatalf("schema kind = %v", schemaValue.Kind()) }
	rows, err := schema.ToRecordsWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	items, err := rows.ListWithContext(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	nullable, found, err := items[0].FieldWithContext("IsNullable", NewEvaluationContext())
	if err != nil || !found { t.Fatalf("IsNullable field: found=%v err=%v", found, err) }
	if got, valid := nullable.Logical(); !valid || !got {
		t.Fatalf("synthesized column IsNullable = %v; want true", nullable)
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


func TestLazyReorderColumnsReservesBudgetAndRetriesPendingRow(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "label", Value: TextValue("seven")},
	)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "label"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	opens := 0
	lazy, err := NewLazyTable(source.Columns(), func() (TableRowIterator, error) {
		opens++
		return source.Iterate()
	})
	if err != nil {
		t.Fatal(err)
	}

	// The request snapshot (96), workspace (256), and output schema (96)
	// are reserved at construction. The row wrapper reserves 64 bytes and
	// the two-field output record needs another 72 bytes.
	first := NewEvaluationContextWithLimits(nil, 10, 96+256+96+64+71)
	value, err := tableReorderColumns([]Value{
		TableValue(lazy),
		ListValue(TextValue("label"), TextValue("id")),
	}, first)
	if err != nil {
		t.Fatalf("construct ReorderColumns: %v", err)
	}
	if opens != 0 {
		t.Fatalf("source opened during construction %d times; want 0", opens)
	}
	reordered, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v; want table", value.Kind())
	}
	if reordered.Plan().Operation != "ReorderColumns" {
		t.Fatalf("plan operation = %q; want ReorderColumns", reordered.Plan().Operation)
	}

	iterator, err := reordered.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte-limit failure", ok, err)
	}
	if got := first.BytesConsumed(); got != 96+256+96 {
		t.Fatalf("first context retained %d bytes after failed reorder; want construction reservations %d", got, 96+256+96)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 4096)
	got, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want pending reordered row", ok, err)
	}
	fields, err := got.FieldsWithContext(retry)
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 || fields[0].Name != "label" || fields[0].Value.String() != TextValue("seven").String() ||
		fields[1].Name != "id" || fields[1].Value.String() != "7" {
		t.Fatalf("retried row fields = %#v; want label, id in requested order", fields)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("post-retry Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
	if opens != 1 {
		t.Fatalf("source opened %d times; want exactly once", opens)
	}
}

func TestTableReorderColumnsRejectsWorkspaceBudgetBeforeSchemaConstruction(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	context := NewEvaluationContextWithLimits(nil, 10, 48+127)
	_, err = tableReorderColumns([]Value{TableValue(table), TextValue("id")}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("ReorderColumns error = %v, want workspace budget error", err)
	}
	if got := context.BytesConsumed(); got != 48 {
		t.Fatalf("retained bytes = %d, want only scalar name snapshot reservation 48", got)
	}
}

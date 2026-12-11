package runtime

import (
	"math/big"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func mustRecord(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	return value
}


func TestTableCloneDetachesOwnedSlicesAndPlanMetadata(t *testing.T) {
	source := &Table{
		columns: []TableColumn{{Name: "id"}, {Name: "name"}},
		rows: []Value{NumberFromInt64(1)},
		filterPredicates: []Value{LogicalValue(true)},
		projectionNames: []string{"id"},
		renameNames: map[string]string{"old": "new"},
		planSources: []*Table{{planOperation: "LiveInput"}},
		planSourceNodes: []TablePlanNode{{
			Operation: "DetachedInput",
			OutputColumns: []string{"id"},
			ColumnLineage: []ColumnLineage{{
				OutputName: "id",
				SourcePath: []string{"nested", "id"},
				SourceColumns: []string{"source_id"},
				Sources: []ColumnLineageSource{{Path: []string{"record", "id"}}},
			}},
			Children: []TablePlanNode{{Operation: "Leaf"}},
		}},
		columnLineage: []ColumnLineage{{
			OutputName: "name",
			SourcePath: []string{"record", "name"},
			SourceColumns: []string{"source_name"},
			Sources: []ColumnLineageSource{{Path: []string{"nested", "name"}}},
		}},
	}
	clone := source.clone()
	clone.columns[0].Name = "changed"
	clone.rows[0] = TextValue("changed")
	clone.filterPredicates[0] = LogicalValue(false)
	clone.projectionNames[0] = "changed"
	clone.renameNames["old"] = "changed"
	clone.planSources[0] = nil
	clone.planSourceNodes[0].Operation = "Changed"
	clone.planSourceNodes[0].OutputColumns[0] = "changed"
	clone.planSourceNodes[0].ColumnLineage[0].SourcePath[0] = "changed"
	clone.planSourceNodes[0].ColumnLineage[0].Sources[0].Path[0] = "changed"
	clone.planSourceNodes[0].Children[0].Operation = "ChangedLeaf"
	clone.columnLineage[0].SourcePath[0] = "changed"
	clone.columnLineage[0].SourceColumns[0] = "changed"
	clone.columnLineage[0].Sources[0].Path[0] = "changed"

	predicate, predicateOK := source.filterPredicates[0].Logical()
	if source.columns[0].Name != "id" || source.rows[0].String() != "1" ||
		!predicateOK || !predicate ||
		source.projectionNames[0] != "id" || source.renameNames["old"] != "new" ||
		source.planSources[0] == nil {
		t.Fatal("Table.clone shared mutable table-owned slices or maps")
	}
	if source.planSourceNodes[0].Operation != "DetachedInput" ||
		source.planSourceNodes[0].OutputColumns[0] != "id" ||
		source.planSourceNodes[0].ColumnLineage[0].SourcePath[0] != "nested" ||
		source.planSourceNodes[0].ColumnLineage[0].Sources[0].Path[0] != "record" ||
		source.planSourceNodes[0].Children[0].Operation != "Leaf" {
		t.Fatal("Table.clone shared detached plan metadata")
	}
	if source.columnLineage[0].SourcePath[0] != "record" ||
		source.columnLineage[0].SourceColumns[0] != "source_name" ||
		source.columnLineage[0].Sources[0].Path[0] != "nested" {
		t.Fatal("Table.clone shared column lineage metadata")
	}

	empty := (&Table{}).clone()
	if empty.planSourceNodes != nil {
		t.Fatal("empty detached plan nodes should remain nil after cloning")
	}
}

func BenchmarkTableCloneWideSchemaAndLineage(b *testing.B) {
	const width = 128
	table := &Table{
		columns: make([]TableColumn, width),
		columnLineage: make([]ColumnLineage, width),
		planSourceNodes: []TablePlanNode{{
			Operation: "Input",
			Children: []TablePlanNode{{Operation: "Leaf"}},
		}},
	}
	for i := 0; i < width; i++ {
		table.columns[i] = TableColumn{Name: "column"}
		table.columnLineage[i] = ColumnLineage{
			OutputName: "output",
			SourcePath: []string{"nested", "field"},
			SourceColumns: []string{"source_a", "source_b"},
			Sources: []ColumnLineageSource{{Path: []string{"record", "field"}}},
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = table.clone()
	}
}


func TestCloneColumnLineageBatchesStorageWithoutAliasing(t *testing.T) {
	source := []ColumnLineage{
		{
			OutputName: "first",
			SourcePath: []string{"record", "first"},
			SourceColumns: []string{"a", "b"},
			References: []ColumnDependencyReference{{Column: "a", AccessKind: "direct_row"}},
			Sources: []ColumnLineageSource{
				{InputIndex: 0, ColumnName: "a", Path: []string{"left", "a"}},
				{InputIndex: 1, ColumnName: "b", Path: []string{"right", "b"}},
			},
		},
		{
			OutputName: "second",
			SourcePath: []string{"record", "second"},
			SourceColumns: []string{"c"},
			References: []ColumnDependencyReference{{Column: "c", AccessKind: "row_alias"}},
			Sources: []ColumnLineageSource{{InputIndex: 0, ColumnName: "c", Path: []string{"nested", "c"}}},
		},
	}
	clone := cloneColumnLineage(source)
	if len(clone) != len(source) {
		t.Fatalf("clone length = %d, want %d", len(clone), len(source))
	}

	clone[0].SourcePath[0] = "changed"
	clone[0].SourceColumns[0] = "changed"
	clone[0].References[0].Column = "changed"
	clone[0].Sources[0].ColumnName = "changed"
	clone[0].Sources[0].Path[0] = "changed"
	clone[1].SourcePath[0] = "changed"
	clone[1].Sources[0].Path[0] = "changed"

	if source[0].SourcePath[0] != "record" ||
		source[0].SourceColumns[0] != "a" ||
		source[0].References[0].Column != "a" ||
		source[0].Sources[0].ColumnName != "a" ||
		source[0].Sources[0].Path[0] != "left" ||
		source[1].SourcePath[0] != "record" ||
		source[1].Sources[0].Path[0] != "nested" {
		t.Fatal("cloned lineage aliases source storage")
	}

	clone[0].SourcePath[0] = "first-only"
	if clone[1].SourcePath[0] != "changed" {
		t.Fatal("separate lineage path slices overlap")
	}

	appendClone := cloneColumnLineage(source)
	appendClone[0].SourcePath = append(appendClone[0].SourcePath, "extra")
	appendClone[0].SourceColumns = append(appendClone[0].SourceColumns, "extra")
	appendClone[0].References = append(appendClone[0].References, ColumnDependencyReference{Column: "extra"})
	appendClone[0].Sources = append(appendClone[0].Sources, ColumnLineageSource{ColumnName: "extra"})
	appendClone[0].Sources[0].Path = append(appendClone[0].Sources[0].Path, "extra")
	if appendClone[0].SourceColumns[0] != "a" ||
		appendClone[0].References[0].Column != "a" ||
		appendClone[0].Sources[0].ColumnName != "a" ||
		appendClone[1].SourcePath[0] != "record" ||
		appendClone[1].References[0].Column != "c" ||
		appendClone[1].Sources[0].ColumnName != "c" {
		t.Fatal("appending to a cloned lineage slice overwrote an adjacent slice")
	}
	if got := cloneColumnLineage(nil); got != nil {
		t.Fatalf("nil lineage clone = %#v, want nil", got)
	}
	if got := cloneColumnLineage([]ColumnLineage{}); got != nil {
		t.Fatalf("empty lineage clone = %#v, want nil", got)
	}
}

func BenchmarkCloneColumnLineageWide(b *testing.B) {
	const width = 256
	lineage := make([]ColumnLineage, width)
	for i := range lineage {
		lineage[i] = ColumnLineage{
			OutputName: "output",
			SourcePath: []string{"record", "nested", "field"},
			SourceColumns: []string{"source_a", "source_b"},
			References: []ColumnDependencyReference{
				{Column: "source_a", AccessKind: "direct_row"},
				{Column: "source_b", AccessKind: "row_alias"},
			},
			Sources: []ColumnLineageSource{
				{InputIndex: 0, ColumnName: "source_a", Path: []string{"left", "a"}},
				{InputIndex: 1, ColumnName: "source_b", Path: []string{"right", "b"}},
			},
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = cloneColumnLineage(lineage)
	}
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
			return LogicalValue(number.Cmp(new(big.Rat).SetInt64(2)) >= 0), nil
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
	if got := evaluate("Table.RowCount(Table.TransformColumns(Table.SelectRows(source, each [id] > 1), {{\"id\", each _ * 2}}))").String(); got != "2" {
		t.Fatalf("lazy filter/transform pipeline count = %s", got)
	}
	transformedValue := evaluate("Table.TransformColumns(source, {{\"id\", each _ * 10}})")
	transformedTable, ok := transformedValue.Table()
	if !ok { t.Fatal("Table.TransformColumns did not return a table") }
	transformedMaterialized, err := transformedTable.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	transformedID, _ := transformedMaterialized.rows[0].Field("id")
	if transformedID.String() != "10" { t.Fatalf("TransformColumns first id = %s", transformedID) }
	sortedValue := evaluate("Table.Sort(source, {{\"id\", Order.Descending}})")
	sortedTable, ok := sortedValue.Table()
	if !ok { t.Fatal("Table.Sort did not return a table") }
	firstID, _, _ := sortedTable.rows[0].FieldWithContext("id", NewEvaluationContext())
	if firstID.String() != "3" { t.Fatalf("descending first id = %s", firstID) }
	if got := evaluate("Order.Ascending").String(); got != "0" { t.Fatalf("Order.Ascending = %s", got) }
	if got := evaluate("Table.ColumnNames(Table.SelectColumns(source, {\"name\", \"id\"}))").String(); got != "{\"name\", \"id\"}" { t.Fatalf("SelectColumns = %s", got) }
	if got := evaluate("Table.ColumnNames(Table.RenameColumns(source, {{\"id\", \"key\"}}))").String(); got != "{\"key\", \"name\"}" { t.Fatalf("RenameColumns = %s", got) }
	if got := evaluate("Table.ColumnNames(Table.RemoveColumns(source, {\"name\"}))").String(); got != "{\"id\"}" { t.Fatalf("RemoveColumns = %s", got) }
	if got := evaluate("Table.RowCount(Table.Distinct(source))").String(); got != "3" { t.Fatalf("Distinct = %s", got) }
}

func TestTableColumnProjectionRenameAndDistinct(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "left", Value: NumberFromInt64(1)}, RecordField{Name: "right", Value: TextValue("x")}),
		mustRecord(t, RecordField{Name: "left", Value: NumberFromInt64(1)}, RecordField{Name: "right", Value: TextValue("x")}),
		mustRecord(t, RecordField{Name: "left", Value: NumberFromInt64(2)}, RecordField{Name: "right", Value: TextValue("y")}),
	}
	table, err := NewTable([]TableColumn{{Name: "left"}, {Name: "right"}}, rows)
	if err != nil { t.Fatal(err) }
	distinct, err := table.Distinct(NewEvaluationContext())
	if err != nil || distinct.RowCount() != 2 { t.Fatalf("distinct rows = %v, %v", distinct, err) }

	renamed, err := table.RenameColumns([][2]string{{"left", "right"}, {"right", "left"}})
	if err != nil { t.Fatal(err) }
	if names := renamed.ColumnNames(); names[0] != "right" || names[1] != "left" {
		t.Fatalf("swapped columns = %v", names)
	}
	first, _ := renamed.rows[0].Field("right")
	if first.String() != "1" { t.Fatalf("swapped row value = %s", first) }

	selected, err := table.SelectColumns([]string{"right"})
	if err != nil || len(selected.ColumnNames()) != 1 || selected.ColumnNames()[0] != "right" {
		t.Fatalf("selected columns = %v, %v", selected, err)
	}
	removed, err := table.RemoveColumns([]string{"left"})
	if err != nil || len(removed.ColumnNames()) != 1 || removed.ColumnNames()[0] != "right" {
		t.Fatalf("removed columns = %v, %v", removed, err)
	}
}

func TestTableColumnMetadataSurvivesSchemaTransforms(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &numberType},
		{Name: "note", TypeName: "text", Type: &textType, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }

	assertColumn := func(table *Table, name, typeName string, optional bool) {
		t.Helper()
		for _, column := range table.Columns() {
			if column.Name != name { continue }
			if column.Type == nil || column.Type.String() != typeName || column.Optional != optional {
				t.Fatalf("column %q metadata = type %v optional=%t; want %s optional=%t", name, column.Type, column.Optional, typeName, optional)
			}
			return
		}
		t.Fatalf("column %q not found in %v", name, table.ColumnNames())
	}

	selected, err := source.SelectColumns([]string{"note", "id"})
	if err != nil { t.Fatal(err) }
	assertColumn(selected, "id", "number", false)
	assertColumn(selected, "note", "text", true)

	renamed, err := selected.RenameColumns([][2]string{{"note", "description"}, {"id", "key"}})
	if err != nil { t.Fatal(err) }
	assertColumn(renamed, "key", "number", false)
	assertColumn(renamed, "description", "text", true)

	removed, err := renamed.RemoveColumns([]string{"description"})
	if err != nil { t.Fatal(err) }
	assertColumn(removed, "key", "number", false)
	if len(removed.Columns()) != 1 { t.Fatalf("remaining columns = %v", removed.ColumnNames()) }

	// Returned schema metadata is detached from the table's internal schema.
	columns := removed.Columns()
	columns[0].Name = "corrupted"
	columns[0].Type.Name = "text"
	if got := removed.Columns()[0].Name; got != "key" { t.Fatalf("schema mutation leaked: %q", got) }
	if got := removed.Columns()[0].Type.String(); got != "number" { t.Fatalf("type mutation leaked: %q", got) }
}

func TestTypedTableColumnsValidateMaterializedRows(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := NewTable([]TableColumn{{Name: "id", Type: &numberType}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	})
	if err != nil { t.Fatal(err) }
	if got := table.Columns()[0].Type.String(); got != "number" { t.Fatalf("column type = %s", got) }
	if _, err := NewTable([]TableColumn{{Name: "id", Type: &numberType}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: TextValue("seven")}),
	}); err == nil { t.Fatal("expected typed column mismatch") }
}

func TestTypedTableColumnsValidateLazyRowsOnConsumption(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	lazy, err := NewLazyTable([]TableColumn{{Name: "id", Type: &numberType}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}), mustRecord(t, RecordField{Name: "id", Value: TextValue("bad")})}}, nil
	})
	if err != nil { t.Fatal(err) }
	iterator, err := lazy.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok { t.Fatalf("first row: ok=%v err=%v", ok, err) }
	if _, _, err := iterator.Next(NewEvaluationContext()); err == nil { t.Fatal("expected lazy row type mismatch") }
}

func TestOptionalTypedTableColumnNormalizesMissingToNull(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := NewTable([]TableColumn{{Name: "id", Type: &numberType, Optional: true}}, []Value{mustRecord(t)})
	if err != nil { t.Fatal(err) }
	value, found := table.rows[0].Field("id")
	if !found || value.Kind() != KindNull { t.Fatalf("optional missing field = %v, found=%v", value, found) }
	// The current normalized row representation uses null for optional absence;
	// iteration must preserve that interpretation on subsequent validation.
	lazy, err := NewLazyTable([]TableColumn{{Name: "id", Type: &numberType, Optional: true}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{mustRecord(t)}}, nil
	})
	if err != nil { t.Fatal(err) }
	materialized, err := lazy.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 1 { t.Fatalf("materialized rows = %d", materialized.RowCount()) }
}


func TestTypedAddColumnAndTransformColumns(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	source, err := NewTable([]TableColumn{{Name: "id", Type: &numberType}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	badAdded, err := source.AddColumnTypedLazy("label", &numberType, FunctionValue(&NativeFunction{
		Name: "wrong-type", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return TextValue("not-number"), nil },
	}))
	if err != nil { t.Fatal(err) }
	if _, err := badAdded.Materialize(NewEvaluationContext(), 0); err == nil { t.Fatal("expected AddColumn type mismatch") }

	goodAdded, err := source.AddColumnTypedLazy("label", &textType, FunctionValue(&NativeFunction{
		Name: "label", Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) { return TextValue("one"), nil },
	}))
	if err != nil { t.Fatal(err) }
	if _, err := goodAdded.Materialize(NewEvaluationContext(), 0); err != nil { t.Fatalf("typed AddColumn: %v", err) }
	if got := goodAdded.Columns()[1].Type.String(); got != "text" { t.Fatalf("added column type = %s", got) }

	transformed, err := source.TransformColumnsLazy([]TableColumnTransform{{
		Column: "id", Type: &textType,
		Function: FunctionValue(&NativeFunction{
			Name: "format-id", Parameters: []NativeParameter{{Name: "value"}},
			Implementation: func([]Value) (Value, error) { return TextValue("one"), nil },
		}),
	}}, Value{})
	if err != nil { t.Fatal(err) }
	if _, err := transformed.Materialize(NewEvaluationContext(), 0); err != nil { t.Fatalf("typed TransformColumns: %v", err) }
	if got := transformed.Columns()[0].Type.String(); got != "text" { t.Fatalf("transformed column type = %s", got) }

	invalid, err := source.TransformColumnsLazy([]TableColumnTransform{{
		Column: "id", Type: &numberType,
		Function: FunctionValue(&NativeFunction{
			Name: "wrong-id", Parameters: []NativeParameter{{Name: "value"}},
			Implementation: func([]Value) (Value, error) { return TextValue("bad"), nil },
		}),
	}}, Value{})
	if err != nil { t.Fatal(err) }
	if _, err := invalid.Materialize(NewEvaluationContext(), 0); err == nil { t.Fatal("expected TransformColumns type mismatch") }
}


func TestTableSortUsesSharedNullAndLogicalOrdering(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"key", Value:LogicalValue(true)}, RecordField{Name:"id", Value:TextValue("true-1")}),
		mustRecord(t, RecordField{Name:"key", Value:NullValue()}, RecordField{Name:"id", Value:TextValue("null")}),
		mustRecord(t, RecordField{Name:"key", Value:LogicalValue(false)}, RecordField{Name:"id", Value:TextValue("false")}),
		mustRecord(t, RecordField{Name:"key", Value:LogicalValue(true)}, RecordField{Name:"id", Value:TextValue("true-2")}),
	}
	table, err := NewTable([]TableColumn{{Name:"key"}, {Name:"id"}}, rows)
	if err != nil { t.Fatal(err) }
	sorted, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column:"key"}}, Value{})
	if err != nil { t.Fatal(err) }
	want := []string{"null", "false", "true-1", "true-2"}
	for i, row := range sorted.Rows() {
		id, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !found { t.Fatalf("row %d id: found=%v err=%v", i, found, fieldErr) }
		if got, _ := id.Text(); got != want[i] { t.Fatalf("row %d id=%q, want %q", i, got, want[i]) }
	}
	descending, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column:"key", Descending:true}}, Value{})
	if err != nil { t.Fatal(err) }
	first, _, _ := descending.Rows()[0].FieldWithContext("key", NewEvaluationContext())
	if first.String() != "true" { t.Fatalf("descending first key = %s, want true", first) }
}

func TestTableSortRejectsHeterogeneousKeysAndDuplicateCriteria(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name:"key", Value:TextValue("one")}),
	}
	table, err := NewTable([]TableColumn{{Name:"key"}}, rows)
	if err != nil { t.Fatal(err) }
	if _, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column:"key"}}, Value{}); err == nil {
		t.Fatal("expected heterogeneous key comparison error")
	}
	if _, err := table.SortBy(NewEvaluationContext(), []SortCriterion{{Column:"key"}, {Column:"key"}}, Value{}); err == nil {
		t.Fatal("expected duplicate sort criterion error")
	}
}


func TestRenameColumnsKeepsLazyTableLazy(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rows := []Value{
		mustRecord(t, RecordField{Name: "name", Value: TextValue("Ada")}),
		mustRecord(t, RecordField{Name: "name", Value: TextValue("Grace")}),
	}
	factoryCalls := 0
	source, err := NewLazyTable([]TableColumn{
		{Name: "name", TypeName: textType.String(), Type: &textType},
	}, func() (TableRowIterator, error) {
		factoryCalls++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }

	renamed, err := source.RenameColumnsWithContext(NewEvaluationContext(), [][2]string{{"name", "person"}})
	if err != nil { t.Fatal(err) }
	if factoryCalls != 0 {
		t.Fatalf("rename opened source iterator %d times before consumption", factoryCalls)
	}
	if renamed.Plan().Operation != "RenameColumns" {
		t.Fatalf("rename plan operation = %q", renamed.Plan().Operation)
	}
	columns := renamed.Columns()
	if len(columns) != 1 || columns[0].Name != "person" ||
		columns[0].Type == nil || columns[0].Type.String() != "text" {
		t.Fatalf("renamed schema = %#v", columns)
	}

	materialized, err := renamed.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if factoryCalls != 1 {
		t.Fatalf("source iterator factory calls = %d, want 1", factoryCalls)
	}
	if materialized.RowCount() != 2 { t.Fatalf("materialized rows = %d", materialized.RowCount()) }
	for i, want := range []string{"Ada", "Grace"} {
		value, found := materialized.rows[i].Field("person")
		if !found || value.String() != "\""+want+"\"" {
			t.Fatalf("row %d renamed value = %v found=%t, want %q", i, value, found, want)
		}
		if _, oldFound := materialized.rows[i].Field("name"); oldFound {
			t.Fatalf("row %d retained old field name", i)
		}
	}
}

// TestNewTableNormalizesEveryInputRowInOrder guards the constructor boundary:
// all supplied rows must be copied and normalized, in input order.
func TestNewTableNormalizesEveryInputRowInOrder(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "name", Value: TextValue("first")},
			RecordField{Name: "id", Value: NumberFromInt64(1)},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "name", Value: TextValue("second")},
		),
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, rows)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	if got := table.RowCount(); got != len(rows) {
		t.Fatalf("row count = %d, want %d", got, len(rows))
	}
	for i, want := range []struct {
		id   string
		name string
	}{
		{id: "1", name: "first"},
		{id: "2", name: "second"},
	} {
		fields, materialized := table.rows[i].recordFieldsView()
		if !materialized || len(fields) != 2 || fields[0].Name != "id" || fields[1].Name != "name" {
			t.Fatalf("row %d normalized fields = %#v, materialized=%t; want schema order [id name]", i, fields, materialized)
		}
		id, foundID, err := table.rows[i].FieldWithContext("id", NewEvaluationContext())
		if err != nil || !foundID || id.String() != want.id {
			t.Fatalf("row %d id = %v, found=%t, err=%v; want %s", i, id, foundID, err, want.id)
		}
		name, foundName, err := table.rows[i].FieldWithContext("name", NewEvaluationContext())
		gotName, isText := name.Text()
		if err != nil || !foundName || !isText || gotName != want.name {
			t.Fatalf("row %d name = %v, found=%t, err=%v; want %q", i, name, foundName, err, want.name)
		}
	}
}

func TestNewTableNormalizesOmittedOptionalColumnsToNull(t *testing.T) {
	input := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	table, err := NewTable([]TableColumn{
		{Name: "id"},
		{Name: "label", Optional: true},
	}, []Value{input})
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	if table.RowCount() != 1 {
		t.Fatalf("row count = %d, want 1", table.RowCount())
	}
	fields, materialized := table.rows[0].recordFieldsView()
	if !materialized || len(fields) != 2 {
		t.Fatalf("normalized row fields = %#v, materialized=%t; want two materialized fields", fields, materialized)
	}
	if fields[0].Name != "id" || fields[1].Name != "label" {
		t.Fatalf("normalized field order = [%q %q], want [id label]", fields[0].Name, fields[1].Name)
	}
	if fields[1].Value.Kind() != KindNull {
		t.Fatalf("omitted optional field kind = %v, want null", fields[1].Value.Kind())
	}
	if originalFields, ok := input.recordFieldsView(); !ok || len(originalFields) != 1 || originalFields[0].Name != "id" {
		t.Fatalf("constructor mutated caller-owned input record: %#v", originalFields)
	}
}

func TestNewTableRejectsMissingRequiredColumn(t *testing.T) {
	input := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	_, err := NewTable([]TableColumn{
		{Name: "id"},
		{Name: "label"},
	}, []Value{input})
	if err == nil {
		t.Fatal("NewTable unexpectedly accepted a row missing required column label")
	}
	if !strings.Contains(err.Error(), "missing required column") || !strings.Contains(err.Error(), "label") {
		t.Fatalf("NewTable error = %v, want missing required column label", err)
	}
}


package runtime

import (
	"context"
	"errors"
	"testing"
	"strings"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableExpandTableColumn(t *testing.T) {
	source := `Table.ToRows(Table.ExpandTableColumn(Table.FromRecords({[id=1, nested=Table.FromRecords({[name="Ada"], [name="Lin"]})], [id=2, nested=Table.FromRecords({[name="Bo"]})]}), "nested", {"name"}, {"person"}))`
	got := evalToString(t, source)
	want := `{{1, "Ada"}, {1, "Lin"}, {2, "Bo"}}`
	if got != want { t.Fatalf("Table.ExpandTableColumn = %s, want %s", got, want) }
}

func TestTableExpandTableColumnSkipsNullAndEmptyNestedTables(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name:"value"}}, []Value{mustRecord(t, RecordField{Name:"value", Value:TextValue("x")})})
	if err != nil { t.Fatal(err) }
	empty, err := NewTable([]TableColumn{{Name:"value"}}, nil)
	if err != nil { t.Fatal(err) }
	rows := []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"nested", Value:TableValue(nested)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"nested", Value:NullValue()}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}, RecordField{Name:"nested", Value:TableValue(empty)}),
	}
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, rows)
	if err != nil { t.Fatal(err) }
	result, err := tableExpandTableColumn([]Value{TableValue(source), TextValue("nested"), ListValue(TextValue("value"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := result.Table()
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != 1 { t.Fatalf("expanded row count = %d", materialized.RowCount()) }
	if got := materialized.Rows()[0].String(); got != `[id = 1, value = "x"]` { t.Fatalf("expanded row = %s", got) }
}

func TestTableExpandTableColumnSkipsMissingOptionalNestedColumnAndContinues(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name: "value", TypeName: "text"}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("kept")}),
	})
	if err != nil { t.Fatal(err) }
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "value", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
	}}}
	sourceRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "nested", Value: TableValue(nested)},
		),
	}
	source, err := NewLazyTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType, Optional: true},
	}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: sourceRows}, nil
	})
	if err != nil { t.Fatal(err) }

	lazyValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	lazy, ok := lazyValue.Table()
	if !ok || lazy == nil { t.Fatal("lazy expansion did not return a table") }
	iterator, err := lazy.Iterate()
	if err != nil { t.Fatal(err) }
	defer iterator.Close()

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next() = (ok=%v, err=%v), want the row after the missing optional nested column", ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "2" {
		t.Fatalf("expanded id = %v, found=%v, err=%v; want 2", id, found, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.String() != "\"kept\"" {
		t.Fatalf("expanded value = %v, found=%v, err=%v; want kept", value, found, err)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("Next() after emitted row = (ok=%v, err=%v), want EOF", ok, err)
	}
}

func TestTableExpandTableColumnPreservesSchemaAndOrdering(t *testing.T) {
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	rowType := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"label", Type:textType},
		{Name:"optional", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}, Optional:true},
	}}
	nestedType := semantic.Type{Kind:semantic.TypeTable, Row:&rowType}
	source, err := NewTable([]TableColumn{
		{Name:"before", TypeName:"number"},
		{Name:"nested", TypeName:nestedType.String(), Type:&nestedType},
		{Name:"after", TypeName:"logical"},
	}, nil)
	if err != nil { t.Fatal(err) }
	result, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"),
		ListValue(TextValue("label"), TextValue("optional")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := result.Table()
	columns := table.Columns()
	if len(columns) != 4 { t.Fatalf("columns = %#v", columns) }
	if columns[0].Name != "before" || columns[1].Name != "label" || columns[2].Name != "optional" || columns[3].Name != "after" {
		t.Fatalf("column order = %#v", columns)
	}
	if columns[1].Type == nil || columns[1].Type.String() != "text" || columns[1].Optional {
		t.Errorf("label type = %#v", columns[1])
	}
	if columns[2].Type == nil || columns[2].Type.String() != "number" || !columns[2].Optional {
		t.Errorf("optional type = %#v", columns[2])
	}
}

func TestTableExpandTableColumnIsLazyAndRepeatable(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name:"v"}}, []Value{mustRecord(t, RecordField{Name:"v", Value:NumberFromInt64(4)})})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"nested", Value:TableValue(nested)})
	opens := 0
	source, err := NewLazyTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:[]Value{outerRow}}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableExpandTableColumn([]Value{TableValue(source), TextValue("nested"), ListValue(TextValue("v"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := result.Table()
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "ExpandTableColumn" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatal(readErr) }
		if materialized.RowCount() != 1 { t.Fatalf("pass %d rows = %d", pass, materialized.RowCount()) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableExpandTableColumnRejectsInvalidArguments(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name:"x"}}, nil)
	if err != nil { t.Fatal(err) }
	source, err := NewTable([]TableColumn{{Name:"nested"}}, []Value{mustRecord(t, RecordField{Name:"nested", Value:TableValue(nested)})})
	if err != nil { t.Fatal(err) }
	cases := [][]Value{
		{TableValue(source), TextValue("missing"), ListValue(TextValue("x"))},
		{TableValue(source), TextValue("nested"), ListValue()},
		{TableValue(source), TextValue("nested"), ListValue(TextValue("x"), TextValue("x"))},
		{TableValue(source), TextValue("nested"), ListValue(TextValue("x")), ListValue(TextValue("a"), TextValue("b"))},
		{TableValue(source), TextValue("nested"), ListValue(TextValue("x")), ListValue(TextValue("nested"))},
	}
	for _, args := range cases {
		if _, err := tableExpandTableColumn(args, NewEvaluationContext()); err == nil { t.Errorf("args %#v: expected error", args) }
	}
}


func TestTableExpandTableColumnEagerMatchesLazyNullAndEmptySemantics(t *testing.T) {
	nested, err := NewTable([]TableColumn{{Name:"value", TypeName:"text"}}, []Value{
		mustRecord(t, RecordField{Name:"value", Value:TextValue("kept")}),
	})
	if err != nil { t.Fatal(err) }
	empty, err := NewTable([]TableColumn{{Name:"value", TypeName:"text"}}, nil)
	if err != nil { t.Fatal(err) }
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"nested", Value:TableValue(nested)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"nested", Value:NullValue()}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(3)}, RecordField{Name:"nested", Value:TableValue(empty)}),
	})
	if err != nil { t.Fatal(err) }

	eager, err := source.ExpandTableColumn(NewEvaluationContext(), "nested", []string{"value"}, []string{"expanded"})
	if err != nil { t.Fatal(err) }
	if eager.RowCount() != 1 { t.Fatalf("eager row count = %d, want 1", eager.RowCount()) }
	if got := eager.Rows()[0].String(); got != `[id = 1, expanded = "kept"]` {
		t.Fatalf("eager row = %s", got)
	}

	lazyValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")), ListValue(TextValue("expanded")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	lazy, _ := lazyValue.Table()
	materialized, err := lazy.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if materialized.RowCount() != eager.RowCount() || materialized.Rows()[0].String() != eager.Rows()[0].String() {
		t.Fatalf("eager/lazy results differ: eager=%v lazy=%v", eager.Rows(), materialized.Rows())
	}
}

func TestTableExpandTableColumnEagerUsesDeclaredSchemaForEmptyOuterTable(t *testing.T) {
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	rowType := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"label", Type:textType},
		{Name:"optional", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}, Optional:true},
	}}
	nestedType := semantic.Type{Kind:semantic.TypeTable, Row:&rowType}
	source, err := NewTable([]TableColumn{
		{Name:"nested", TypeName:nestedType.String(), Type:&nestedType},
	}, nil)
	if err != nil { t.Fatal(err) }
	result, err := source.ExpandTableColumn(NewEvaluationContext(), "nested", []string{"label", "optional"}, nil)
	if err != nil { t.Fatal(err) }
	columns := result.Columns()
	if len(columns) != 2 { t.Fatalf("columns = %#v", columns) }
	if columns[0].Name != "label" || columns[0].Type == nil || columns[0].Type.String() != "text" {
		t.Errorf("label column = %#v", columns[0])
	}
	if columns[1].Name != "optional" || columns[1].Type == nil || columns[1].Type.String() != "number" || !columns[1].Optional {
		t.Errorf("optional column = %#v", columns[1])
	}
}


func TestTableExpandTableColumnRejectsUndeclaredNestedFieldForZeroRows(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "known", Type: textType},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, err = tableExpandTableColumn([]Value{
		TableValue(source),
		TextValue("nested"),
		ListValue(TextValue("missing")),
	}, NewEvaluationContext())
	if err == nil || !strings.Contains(err.Error(), `nested field "missing" is not declared`) {
		t.Fatalf("ExpandTableColumn error = %v; want undeclared nested-field error even with zero rows", err)
	}
}


func TestExpandTableColumnLineageRetainsNestedFieldPath(t *testing.T) {
	rowType := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"label", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}},
		{Name:"count", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}},
	}}
	nestedType := semantic.Type{Kind:semantic.TypeTable, Row:&rowType}
	source, err := NewTable([]TableColumn{
		{Name:"id", TypeName:"number"},
		{Name:"nested", TypeName:nestedType.String(), Type:&nestedType},
	}, nil)
	if err != nil { t.Fatal(err) }
	expanded, err := source.ExpandTableColumn(NewEvaluationContext(), "nested",
		[]string{"label", "count"}, []string{"item_label", "item_count"})
	if err != nil { t.Fatal(err) }
	lineage := expanded.Plan().ColumnLineage
	if len(lineage) != 3 { t.Fatalf("lineage = %#v", lineage) }
	if lineage[0].OutputName != "id" || lineage[0].SourceName != "id" {
		t.Fatalf("pass-through lineage = %#v", lineage[0])
	}
	for i, want := range []struct{name, field string}{
		{"item_label", "label"}, {"item_count", "count"},
	} {
		got := lineage[i+1]
		if got.OutputName != want.name || got.SourceName != "nested" ||
			len(got.SourcePath) != 1 || got.SourcePath[0] != want.field {
			t.Fatalf("nested lineage[%d] = %#v, want output=%q source=nested path=%q", i, got, want.name, want.field)
		}
		graph, graphErr := expanded.TraceColumnLineageGraph(want.name)
		if graphErr != nil { t.Fatalf("trace %q: %v", want.name, graphErr) }
		foundPath := false
		for _, node := range graph.Nodes {
			if node.Column == want.name {
				foundPath = len(node.SourcePath) == 1 && node.SourcePath[0] == want.field
			}
		}
		if !foundPath { t.Fatalf("graph for %q does not retain nested path %q: %#v", want.name, want.field, graph.Nodes) }
		if err := graph.Validate(); err != nil { t.Fatalf("graph for %q invalid: %v", want.name, err) }
	}
}


func TestExpandThenReorderPreservesNestedFieldSchemaAndValues(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
		{Name: "rank", Type: numberType, Optional: true},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{
		{Name: "label", TypeName: textType.String(), Type: &textType},
		{Name: "rank", TypeName: numberType.String(), Type: &numberType, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "label", Value: TextValue("Ada")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "nested", Value: TableValue(nested)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"),
		ListValue(TextValue("label"), TextValue("rank")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, ok := expandedValue.Table()
	if !ok {
		t.Fatalf("expanded kind = %v", expandedValue.Kind())
	}
	reorderedValue, err := tableReorderColumns([]Value{
		expandedValue, ListValue(TextValue("rank"), TextValue("id"), TextValue("label")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	reordered, ok := reorderedValue.Table()
	if !ok {
		t.Fatalf("reordered kind = %v", reorderedValue.Kind())
	}

	columns := reordered.Columns()
	if len(columns) != 3 {
		t.Fatalf("reordered columns = %#v", columns)
	}
	if columns[0].Name != "rank" || columns[0].Type == nil ||
		columns[0].Type.String() != "number" || columns[0].TypeName != "number" ||
		!columns[0].Optional {
		t.Fatalf("rank schema after Expand → Reorder = %#v", columns[0])
	}
	if columns[1].Name != "id" || columns[1].Optional {
		t.Fatalf("id schema after Expand → Reorder = %#v", columns[1])
	}
	if columns[2].Name != "label" || columns[2].Type == nil ||
		columns[2].Type.String() != "text" || columns[2].Optional {
		t.Fatalf("label schema after Expand → Reorder = %#v", columns[2])
	}

	materialized, err := reordered.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("row count = %d, want 1", materialized.RowCount())
	}
	for name, want := range map[string]string{"rank": "null", "id": "1", "label": "\"Ada\""} {
		value, found, fieldErr := materialized.rows[0].FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("field %q = %v found=%t err=%v; want %s", name, value, found, fieldErr, want)
		}
	}
	if expanded.Plan().Operation != "ExpandTableColumn" || reordered.Plan().Operation != "ReorderColumns" {
		t.Fatalf("plan operations = %q then %q", expanded.Plan().Operation, reordered.Plan().Operation)
	}
}


func TestExpandThenRenamePreservesNestedSchemaAndValues(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
		{Name: "rank", Type: numberType, Optional: true},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{
		{Name: "label", TypeName: textType.String(), Type: &textType},
		{Name: "rank", TypeName: numberType.String(), Type: &numberType, Optional: true},
	}, []Value{mustRecord(t, RecordField{Name: "label", Value: TextValue("Ada")})})
	if err != nil { t.Fatal(err) }
	source, err := NewTable([]TableColumn{
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, []Value{mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)})})
	if err != nil { t.Fatal(err) }

	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"),
		ListValue(TextValue("label"), TextValue("rank")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := expandedValue.Table()
	renamed, err := expanded.RenameColumnsWithContext(NewEvaluationContext(), [][2]string{
		{"label", "person_name"}, {"rank", "priority"},
	})
	if err != nil { t.Fatal(err) }

	columns := renamed.Columns()
	if len(columns) != 2 { t.Fatalf("renamed columns = %#v", columns) }
	materialized, err := renamed.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if columns[0].Name != "person_name" || columns[0].Type == nil ||
		columns[0].Type.String() != "text" || columns[0].Optional {
		t.Fatalf("renamed label schema = %#v", columns[0])
	}
	if columns[1].Name != "priority" || columns[1].Type == nil ||
		columns[1].Type.String() != "number" || !columns[1].Optional {
		t.Fatalf("renamed optional schema = %#v", columns[1])
	}
	for _, pair := range []struct{name, want string}{
		{"person_name", "\"Ada\""}, {"priority", "null"},
	} {
		value, found, fieldErr := materialized.rows[0].FieldWithContext(pair.name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != pair.want {
			t.Fatalf("renamed field %q = %v found=%t err=%v; want %s", pair.name, value, found, fieldErr, pair.want)
		}
	}
}


func TestExpandRenameReorderPreservesNestedLineage(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, nil)
	if err != nil { t.Fatal(err) }

	expanded, err := source.ExpandTableColumn(NewEvaluationContext(), "nested",
		[]string{"label"}, []string{"item_label"})
	if err != nil { t.Fatal(err) }
	renamed, err := expanded.RenameColumnsWithContext(NewEvaluationContext(),
		[][2]string{{"item_label", "person_name"}})
	if err != nil { t.Fatal(err) }
	reorderedValue, err := tableReorderColumns([]Value{
		TableValue(renamed), ListValue(TextValue("person_name"), TextValue("id")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	reordered, ok := reorderedValue.Table()
	if !ok { t.Fatal("ReorderColumns did not return a table") }

	lineage := reordered.Plan().ColumnLineage
	if len(lineage) != 2 { t.Fatalf("combined lineage = %#v", lineage) }
	if lineage[0].OutputName != "person_name" || lineage[0].SourceName != "nested" ||
		len(lineage[0].SourcePath) != 1 || lineage[0].SourcePath[0] != "label" {
		t.Fatalf("renamed nested lineage = %#v", lineage[0])
	}
	graph, err := reordered.TraceColumnLineageGraph("person_name")
	if err != nil { t.Fatalf("trace renamed nested column: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate renamed nested graph: %v", err) }
	found := false
	for _, node := range graph.Nodes {
		if node.Column == "person_name" &&
			len(node.SourcePath) == 1 && node.SourcePath[0] == "label" {
			found = true
		}
	}
	if !found { t.Fatalf("renamed nested path missing from lineage graph: %#v", graph.Nodes) }

	plan := reordered.Plan()
	if plan.Operation != "ReorderColumns" || len(plan.Children) != 1 ||
		plan.Children[0].Operation != "RenameColumns" ||
		len(plan.Children[0].Children) != 1 ||
		plan.Children[0].Children[0].Operation != "ExpandTableColumn" {
		t.Fatalf("combined plan shape = %#v", plan)
	}
}


func TestEagerSelectAndRenamePreserveNestedLineage(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: textType},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, nil)
	if err != nil { t.Fatal(err) }
	expanded, err := source.ExpandTableColumn(NewEvaluationContext(), "nested",
		[]string{"label"}, []string{"item_label"})
	if err != nil { t.Fatal(err) }
	eager, err := expanded.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	materializedLineage := eager.Plan().ColumnLineage
	if len(materializedLineage) != 2 || materializedLineage[1].OutputName != "item_label" ||
		materializedLineage[1].SourceName != "nested" ||
		len(materializedLineage[1].SourcePath) != 1 ||
		materializedLineage[1].SourcePath[0] != "label" {
		t.Fatalf("materialized nested lineage = %#v", materializedLineage)
	}
	if eager.Plan().Operation != "Materialize" {
		t.Fatalf("materialized plan operation = %q", eager.Plan().Operation)
	}
	renamed, err := eager.RenameColumnsWithContext(NewEvaluationContext(),
		[][2]string{{"item_label", "person_name"}})
	if err != nil { t.Fatal(err) }
	selected, err := renamed.SelectColumnsWithContext(NewEvaluationContext(), []string{"person_name"})
	if err != nil { t.Fatal(err) }
	lineage := selected.Plan().ColumnLineage
	if len(lineage) != 1 || lineage[0].OutputName != "person_name" ||
		lineage[0].SourceName != "nested" || len(lineage[0].SourcePath) != 1 ||
		lineage[0].SourcePath[0] != "label" {
		t.Fatalf("eager select/rename lineage = %#v", lineage)
	}
	graph, err := selected.TraceColumnLineageGraph("person_name")
	if err != nil { t.Fatalf("trace eager lineage: %v", err) }
	if err := graph.Validate(); err != nil { t.Fatalf("validate eager lineage: %v", err) }
}


func TestExpandTableColumnReservesCompleteOutputFieldVector(t *testing.T) {
	pendingOuter := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "left", Value: TextValue("a")},
		RecordField{Name: "right", Value: TextValue("b")},
		RecordField{Name: "nested", Value: NullValue()},
	)
	pendingNested := mustRecord(t, RecordField{Name: "value", Value: TextValue("x")})
	iterator := &expandTableColumnIterator{
		fields:              []string{"value"},
		outputNames:         []string{"value"},
		optionalFields:      map[string]bool{},
		outerColumnCount:    4,
		pendingOuter:        pendingOuter,
		nested:              &sliceTableIterator{},
		pendingNestedRow:    pendingNested,
		hasPendingNestedRow: true,
	}
	// The complete live set includes the detached outer fields, the selected
	// nested fields, and the final row (three retained outer fields plus one
	// expanded field): 48 + 4*24 + 1*24 + 4*24 = 264 bytes. The old estimate
	// charged only 192 bytes and incorrectly admitted this 200-byte budget.
	ctx := NewEvaluationContextWithLimits(nil, 10, 200)
	_, ok, err := iterator.Next(ctx)
	if ok {
		t.Fatal("unexpected expanded row under an under-sized working-set budget")
	}
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Next error = %v, want ErrEvaluationByteLimit", err)
	}
}


// expandRetryOnceIterator simulates an upstream iterator that can be resumed
// after a context-scoped failure without losing its next logical row.
type expandRetryOnceIterator struct {
	row Value
	transient error
	failed bool
	closed int
}

func (it *expandRetryOnceIterator) Next(*EvaluationContext) (Value, bool, error) {
	if !it.failed {
		it.failed = true
		return Value{}, false, it.transient
	}
	if it.row.IsValid() {
		row := it.row
		it.row = Value{}
		return row, true, nil
	}
	return Value{}, false, nil
}

func (it *expandRetryOnceIterator) Close() error {
	it.closed++
	it.row = Value{}
	return nil
}

func (it *expandRetryOnceIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnRetriesTransientNestedReadWithoutLosingOuterRow(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name:"value", Value:TextValue("retained")})
	transient := context.Canceled
	nestedIterator := &expandRetryOnceIterator{row:nestedRow, transient:transient}
	nested, err := NewLazyTable([]TableColumn{{Name:"value"}}, func() (TableRowIterator, error) {
		return nestedIterator, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name:"id", Value:NumberFromInt64(7)},
		RecordField{Name:"nested", Value:TableValue(nested)},
	)
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, []Value{outerRow})
	if err != nil { t.Fatal(err) }
	resultValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, transient) {
		t.Fatalf("first Next = (ok=%v, err=%v), want transient nested read error", ok, err)
	}
	if nestedIterator.closed != 0 {
		t.Fatalf("nested iterator closed after transient read: %d", nestedIterator.closed)
	}
	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want expanded row", ok, err) }
	if got := row.String(); got != `[id = 7, value = "retained"]` {
		t.Fatalf("retried expanded row = %s", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if nestedIterator.closed != 1 {
		t.Fatalf("nested iterator close calls = %d, want 1", nestedIterator.closed)
	}
}

type expandCountingIterator struct {
	rows []Value
	index int
	closeCalls int
}

func (it *expandCountingIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *expandCountingIterator) Close() error {
	it.closeCalls++
	it.rows = nil
	return nil
}

func (it *expandCountingIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnExplicitCloseClosesNestedAndOuterOnce(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name:"value", Value:TextValue("x")})
	nestedIterator := &expandCountingIterator{rows:[]Value{nestedRow}}
	nested, err := NewLazyTable([]TableColumn{{Name:"value"}}, func() (TableRowIterator, error) {
		return nestedIterator, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name:"id", Value:NumberFromInt64(1)},
		RecordField{Name:"nested", Value:TableValue(nested)},
	)
	outerIterator := &expandCountingIterator{rows:[]Value{outerRow}}
	source, err := NewLazyTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, func() (TableRowIterator, error) {
		return outerIterator, nil
	})
	if err != nil { t.Fatal(err) }
	resultValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next = (ok=%v, err=%v), want row", ok, err)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if nestedIterator.closeCalls != 1 {
		t.Fatalf("nested close calls = %d, want 1", nestedIterator.closeCalls)
	}
	if outerIterator.closeCalls != 1 {
		t.Fatalf("outer close calls = %d, want 1", outerIterator.closeCalls)
	}
}


func TestExpandTableColumnAcceptsNilContextAndPreservesRowOnCancellation(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name:"value", Value:TextValue("ok")})
	nested, err := NewTable([]TableColumn{{Name:"value"}}, []Value{nestedRow})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name:"id", Value:NumberFromInt64(3)},
		RecordField{Name:"nested", Value:TableValue(nested)},
	)
	sourceIterator := &expandCountingIterator{rows:[]Value{outerRow}}
	source, err := NewLazyTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil { t.Fatal(err) }
	resultValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	hostCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled := NewEvaluationContextWithLimits(hostCtx, 100, 4096)
	if _, ok, err := iterator.Next(canceled); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Next = (ok=%v, err=%v), want context cancellation", ok, err)
	}
	if sourceIterator.index != 0 {
		t.Fatalf("outer source advanced under canceled context: index=%d", sourceIterator.index)
	}

	row, ok, err := iterator.Next(nil)
	if err != nil || !ok { t.Fatalf("nil-context retry = (ok=%v, err=%v), want row", ok, err) }
	if got := row.String(); got != `[id = 3, value = "ok"]` {
		t.Fatalf("nil-context row = %s", got)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
}


func TestExpandTableColumnReleasesPartialWorkingSetOnReservationFailure(t *testing.T) {
	nestedRow := mustRecord(t, RecordField{Name:"value", Value:TextValue("nested")})
	nested, err := NewTable([]TableColumn{{Name:"value"}}, []Value{nestedRow})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name:"id", Value:NumberFromInt64(1)},
		RecordField{Name:"nested", Value:TableValue(nested)},
	)
	source, err := NewTable([]TableColumn{{Name:"id"}, {Name:"nested"}}, []Value{outerRow})
	if err != nil { t.Fatal(err) }
	resultValue, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	result, _ := resultValue.Table()
	iterator, err := result.Iterate()
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 48)
	if _, ok, err := iterator.Next(ctx); err == nil || ok {
		t.Fatalf("Next = (ok=%v, err=%v), want reservation failure", ok, err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after partial reservation failure = %d, want 0", got)
	}
}

func TestNestedExpandTableThenListPreservesCursorAcrossTransientListFailure(t *testing.T) {
	listCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			listCalls++
			if listCalls == 1 {
				return Value{}, false, ErrEvaluationByteLimit
			}
			switch index {
			case 0:
				return TextValue("alpha"), true, nil
			case 1:
				return TextValue("beta"), true, nil
			default:
				return Value{}, false, ErrListIndexOutOfRange
			}
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nestedTable, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(17)},
		RecordField{Name: "nested", Value: TableValue(nestedTable)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outerTable, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outerTable), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	tableExpanded, ok := tableExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandTableColumn did not return a table")
	}
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	listExpanded, ok := listExpandedValue.Table()
	if !ok {
		t.Fatal("ExpandListColumn did not return a table")
	}
	iterator, err := listExpanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first nested expansion = (ok=%v, err=%v), want transient list production failure", ok, err)
	}
	first, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("retry first nested item = (ok=%v, err=%v)", ok, err)
	}
	if got, want := first.String(), `[id = 17, items = "alpha"]`; got != want {
		t.Fatalf("first nested output = %s, want %s", got, want)
	}
	second, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("second nested item = (ok=%v, err=%v)", ok, err)
	}
	if got, want := second.String(), `[id = 17, items = "beta"]`; got != want {
		t.Fatalf("second nested output = %s, want %s", got, want)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); err != nil || ok {
		t.Fatalf("nested expansion EOF = (ok=%v, err=%v), want clean EOF", ok, err)
	}
	if listCalls != 4 {
		t.Fatalf("dynamic list producer calls = %d, want 4 (failure, two items, EOF)", listCalls)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer source closes = %d/%d, want exactly once each", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("close after EOF repeated source cleanup: nested/outer=%d/%d", nestedSource.closeCalls, outerSource.closeCalls)
	}
}

func TestNestedExpandTableThenListRetainsAcquiredItemAfterOutputBudgetFailure(t *testing.T) {
	generatorCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			generatorCalls++
			if index == 0 {
				return TextValue("retained"), true, nil
			}
			return Value{}, false, ErrListIndexOutOfRange
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nested, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(41)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil { t.Fatal(err) }

	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	tableExpanded, _ := tableExpandedValue.Table()
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	listExpanded, _ := listExpandedValue.Table()
	iterator, err := listExpanded.Iterate()
	if err != nil { t.Fatal(err) }

	// The nested source and both table schema indexes remain charged while
	// ExpandTableColumn builds its detached output. A 550-byte budget fails
	// during that upstream working set (before the list generator is reached).
	// Allow that peak, but leave less than ExpandListColumn's 144-byte output
	// working set so the failure occurs only after the generator acquires its item.
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 680)
	_, nextOK, nextErr := iterator.Next(tooSmall)
	if nextOK || !errors.Is(nextErr, ErrEvaluationByteLimit) {
		t.Fatalf("budget-limited Next = (ok=%v, err=%v, bytes=%d), want byte limit", nextOK, nextErr, tooSmall.BytesConsumed())
	}
	if generatorCalls != 1 {
		t.Fatalf("generator calls after output reservation failure = %d, want 1 (Next err=%v, bytes=%d)", generatorCalls, nextErr, tooSmall.BytesConsumed())
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("retry Next = (ok=%v, err=%v), want retained item", ok, err) }
	if got, want := row.String(), `[id = 41, items = "retained"]`; got != want {
		t.Fatalf("retry row = %s, want %s", got, want)
	}
	if generatorCalls != 1 {
		t.Fatalf("retry regenerated already-acquired item: calls=%d, want 1", generatorCalls)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer closes = %d/%d, want exactly once", nestedSource.closeCalls, outerSource.closeCalls)
	}
}

func TestNestedExpandTableThenListEarlyCloseReleasesActiveListCursor(t *testing.T) {
	generatorCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, index int64) (Value, bool, error) {
			generatorCalls++
			if index == 0 { return TextValue("one"), true, nil }
			return TextValue("two"), true, nil
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nested, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(42)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil { t.Fatal(err) }
	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	tableExpanded, _ := tableExpandedValue.Table()
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	listExpanded, _ := listExpandedValue.Table()
	iterator, err := listExpanded.Iterate()
	if err != nil { t.Fatal(err) }

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok { t.Fatalf("first Next = (ok=%v, err=%v)", ok, err) }
	if got, want := row.String(), `[id = 42, items = "one"]`; got != want {
		t.Fatalf("first row = %s, want %s", got, want)
	}
	adapter, ok := tableIteratorUnder(iterator).(*expandListColumnIterator)
	if !ok || adapter.items == nil {
		t.Fatal("expected an active inner ListIterator after first output")
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if adapter.items != nil || adapter.hasPendingRow || adapter.hasPendingItem {
		t.Fatalf("adapter retained active list state after Close: items=%v pendingRow=%v pendingItem=%v", adapter.items != nil, adapter.hasPendingRow, adapter.hasPendingItem)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer closes after early Close = %d/%d, want exactly once", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("repeated Close repeated source cleanup: nested/outer=%d/%d", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if generatorCalls != 1 {
		t.Fatalf("early Close advanced dynamic list after first item: calls=%d, want 1", generatorCalls)
	}
}

func TestNestedExpandTableThenListPermanentListFailureClosesBothOwners(t *testing.T) {
	permanentErr := errors.New("permanent dynamic list failure")
	generatorCalls := 0
	dynamicItems := Value{kind: KindList, listGenerator: &listGeneratorData{
		next: func(_ *EvaluationContext, _ int64) (Value, bool, error) {
			generatorCalls++
			return Value{}, false, permanentErr
		},
	}}
	nestedRow := mustRecord(t, RecordField{Name: "items", Value: dynamicItems})
	nestedSource := &expandCountingIterator{rows: []Value{nestedRow}}
	nested, err := NewLazyTable([]TableColumn{{Name: "items"}}, func() (TableRowIterator, error) {
		return nestedSource, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(43)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerSource := &expandCountingIterator{rows: []Value{outerRow}}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerSource, nil
	})
	if err != nil { t.Fatal(err) }
	tableExpandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("items")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	tableExpanded, _ := tableExpandedValue.Table()
	listExpandedValue, err := tableExpandListColumn([]Value{
		TableValue(tableExpanded), TextValue("items"),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	listExpanded, _ := listExpandedValue.Table()
	iterator, err := listExpanded.Iterate()
	if err != nil { t.Fatal(err) }

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, permanentErr) {
		t.Fatalf("permanent failure Next = (ok=%v, err=%v), want original permanent error", ok, err)
	}
	if nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("nested/outer closes after permanent error = %d/%d, want exactly once", nestedSource.closeCalls, outerSource.closeCalls)
	}
	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || !errors.Is(err, permanentErr) {
		t.Fatalf("terminal Next = (ok=%v, err=%v), want stable terminal error", ok, err)
	}
	if generatorCalls != 1 || nestedSource.closeCalls != 1 || outerSource.closeCalls != 1 {
		t.Fatalf("terminal state reran work/cleanup: generator=%d nestedClose=%d outerClose=%d", generatorCalls, nestedSource.closeCalls, outerSource.closeCalls)
	}
}

type expandCloseErrorIterator struct {
	rows []Value
	index int
	closeCalls int
	closeErr error
}

func (it *expandCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *expandCloseErrorIterator) Close() error {
	it.closeCalls++
	it.rows = nil
	return it.closeErr
}

func (it *expandCloseErrorIterator) tableIteratorCleanupPending() bool { return false }

func TestExpandTableColumnJoinsNestedAndOuterCloseFailures(t *testing.T) {
	nestedCloseErr := errors.New("nested cursor close failed")
	outerCloseErr := errors.New("outer cursor close failed")
	nestedRow := mustRecord(t, RecordField{Name: "value", Value: TextValue("nested")})
	nestedCursor := &expandCloseErrorIterator{rows: []Value{nestedRow}, closeErr: nestedCloseErr}
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return nestedCursor, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(51)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerCursor := &expandCloseErrorIterator{rows: []Value{outerRow}, closeErr: outerCloseErr}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerCursor, nil
	})
	if err != nil { t.Fatal(err) }
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := expandedValue.Table()
	cursor, err := expanded.Iterate()
	if err != nil { t.Fatal(err) }
	// A completed cleanup detaches the adapter, so bind it before Close.
	adapter := tableIteratorUnder(cursor).(*expandTableColumnIterator)
	if _, ok, err := cursor.Next(NewEvaluationContext()); err != nil || !ok {
		t.Fatalf("first Next = (ok=%v, err=%v)", ok, err)
	}

	closeErr := cursor.Close()
	if !errors.Is(closeErr, nestedCloseErr) || !errors.Is(closeErr, outerCloseErr) {
		t.Fatalf("Close error = %v, want both nested and outer causes", closeErr)
	}
	if nestedCursor.closeCalls != 1 || outerCursor.closeCalls != 1 {
		t.Fatalf("close calls nested/outer = %d/%d, want exactly once", nestedCursor.closeCalls, outerCursor.closeCalls)
	}
	if repeated := cursor.Close(); !errors.Is(repeated, nestedCloseErr) || !errors.Is(repeated, outerCloseErr) {
		t.Fatalf("repeated Close error = %v, want stable joined causes", repeated)
	}
	if nestedCursor.closeCalls != 1 || outerCursor.closeCalls != 1 {
		t.Fatalf("repeated Close reran cleanup: nested/outer=%d/%d", nestedCursor.closeCalls, outerCursor.closeCalls)
	}
	if adapter.nested != nil || adapter.outer != nil || adapter.pendingOuter.IsValid() || adapter.pendingNestedRow.IsValid() || adapter.pendingSourceRow.IsValid() {
		t.Fatalf("adapter retained resources after failed Close: nested=%v outer=%v", adapter.nested != nil, adapter.outer != nil)
	}
}

func TestExpandTableColumnPreservesNestedCloseFailureWhenNestedReachesEOF(t *testing.T) {
	nestedCloseErr := errors.New("nested EOF close failed")
	outerCloseErr := errors.New("outer cleanup after nested EOF failed")
	nestedCursor := &expandCloseErrorIterator{closeErr: nestedCloseErr}
	nested, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return nestedCursor, nil
	})
	if err != nil { t.Fatal(err) }
	outerRow := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(52)},
		RecordField{Name: "nested", Value: TableValue(nested)},
	)
	outerCursor := &expandCloseErrorIterator{rows: []Value{outerRow}, closeErr: outerCloseErr}
	outer, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "nested"}}, func() (TableRowIterator, error) {
		return outerCursor, nil
	})
	if err != nil { t.Fatal(err) }
	expandedValue, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := expandedValue.Table()
	cursor, err := expanded.Iterate()
	if err != nil { t.Fatal(err) }

	_, ok, nextErr := cursor.Next(NewEvaluationContext())
	if ok || !errors.Is(nextErr, nestedCloseErr) || !errors.Is(nextErr, outerCloseErr) {
		t.Fatalf("Next at nested EOF = (ok=%v, err=%v), want joined nested/outer cleanup failures", ok, nextErr)
	}
	if nestedCursor.closeCalls != 1 || outerCursor.closeCalls != 1 {
		t.Fatalf("close calls nested/outer = %d/%d, want exactly once", nestedCursor.closeCalls, outerCursor.closeCalls)
	}
	if _, ok, err := cursor.Next(NewEvaluationContext()); ok || !errors.Is(err, nestedCloseErr) || !errors.Is(err, outerCloseErr) {
		t.Fatalf("terminal Next = (ok=%v, err=%v), want stable joined cleanup failures", ok, err)
	}
	if err := cursor.Close(); !errors.Is(err, nestedCloseErr) || !errors.Is(err, outerCloseErr) {
		t.Fatalf("terminal Close = %v, want stable joined cleanup failures", err)
	}
	if nestedCursor.closeCalls != 1 || outerCursor.closeCalls != 1 {
		t.Fatalf("terminal calls repeated cleanup: nested/outer=%d/%d", nestedCursor.closeCalls, outerCursor.closeCalls)
	}
}

type expandRetryCloseIterator struct {
	calls int
	failures int
	cause error
}

func (it *expandRetryCloseIterator) Next(*EvaluationContext) (Value, bool, error) {
	return Value{}, false, nil
}

func (it *expandRetryCloseIterator) Close() error {
	it.calls++
	if it.calls <= it.failures {
		return it.cause
	}
	return nil
}

func (it *expandRetryCloseIterator) tableIteratorCleanupPending() bool {
	return it.calls <= it.failures
}

func TestExpandTableColumnRetriesNestedAndOuterCloseIndependently(t *testing.T) {
	nestedErr := errors.New("nested close refund pending")
	outerErr := errors.New("outer close refund pending")
	nested := &expandRetryCloseIterator{failures: 1, cause: nestedErr}
	outer := &expandRetryCloseIterator{failures: 1, cause: outerErr}
	iterator := &expandTableColumnIterator{
		nested: nested,
		outer: outer,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, nestedErr) || !errors.Is(firstErr, outerErr) {
		t.Fatalf("first Close() = %v, want both independent cleanup failures", firstErr)
	}
	if nested.calls != 1 || outer.calls != 1 {
		t.Fatalf("first close calls nested/outer = %d/%d, want 1/1", nested.calls, outer.calls)
	}
	if iterator.nested != nested || iterator.outer != outer {
		t.Fatal("first Close detached an iterator with pending cleanup")
	}

	if err := iterator.Close(); err != nil {
		t.Fatalf("second Close() = %v, want successful cleanup retry", err)
	}
	if nested.calls != 2 || outer.calls != 2 {
		t.Fatalf("retry close calls nested/outer = %d/%d, want 2/2", nested.calls, outer.calls)
	}
	if iterator.nested != nil || iterator.outer != nil {
		t.Fatal("successful retry retained nested or outer iterator")
	}
	if iterator.nestedCloseErr != nil || iterator.outerCloseErr != nil {
		t.Fatalf("successful retry retained stale diagnostics: nested=%v outer=%v", iterator.nestedCloseErr, iterator.outerCloseErr)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("third Close() = %v, want idempotent success", err)
	}
	if nested.calls != 2 || outer.calls != 2 {
		t.Fatalf("third Close replayed child cleanup: nested/outer=%d/%d", nested.calls, outer.calls)
	}
}

func TestExpandTableColumnRetryDoesNotReplayCompletedSiblingClose(t *testing.T) {
	nestedErr := errors.New("nested historical close diagnostic")
	outerErr := errors.New("outer close refund pending")
	nested := &expandCloseErrorIterator{closeErr: nestedErr}
	outer := &expandRetryCloseIterator{failures: 1, cause: outerErr}
	iterator := &expandTableColumnIterator{
		nested: nested,
		outer: outer,
	}

	firstErr := iterator.Close()
	if !errors.Is(firstErr, nestedErr) || !errors.Is(firstErr, outerErr) {
		t.Fatalf("first Close() = %v, want both diagnostics", firstErr)
	}
	if nested.closeCalls != 1 || outer.calls != 1 || iterator.nested != nil || iterator.outer != outer {
		t.Fatalf("first cleanup state nestedCalls=%d outerCalls=%d nested=%p outer=%p", nested.closeCalls, outer.calls, iterator.nested, iterator.outer)
	}

	secondErr := iterator.Close()
	if !errors.Is(secondErr, nestedErr) || errors.Is(secondErr, outerErr) {
		t.Fatalf("second Close() = %v, want only completed nested diagnostic", secondErr)
	}
	if nested.closeCalls != 1 || outer.calls != 2 || iterator.outer != nil {
		t.Fatalf("retry replayed completed sibling or retained owner: nestedCalls=%d outerCalls=%d outer=%p", nested.closeCalls, outer.calls, iterator.outer)
	}
}

func TestExpandTableColumnRetriesNestedCloseAtEOF(t *testing.T) {
	closeErr := errors.New("nested EOF close refund pending")
	nested := &expandRetryCloseIterator{failures: 1, cause: closeErr}
	iterator := &expandTableColumnIterator{nested: nested}

	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || !errors.Is(firstErr, closeErr) {
		t.Fatalf("first Next() = (ok=%v, err=%v), want nested EOF cleanup diagnostic", ok, firstErr)
	}
	if nested.calls != 2 || iterator.nested != nil {
		t.Fatalf("nested cleanup retry calls=%d retained=%v, want 2 calls and detached owner", nested.calls, iterator.nested != nil)
	}
	if iterator.nestedCloseErr != nil || iterator.closeErr != nil {
		t.Fatalf("successful cleanup retry retained stale errors: nested=%v close=%v", iterator.nestedCloseErr, iterator.closeErr)
	}

	if _, ok, err := iterator.Next(NewEvaluationContext()); ok || err != nil {
		t.Fatalf("Next after successful EOF cleanup retry = (ok=%v, err=%v), want EOF", ok, err)
	}
	if nested.calls != 2 {
		t.Fatalf("terminal Next replayed nested Close: calls=%d", nested.calls)
	}
}

func TestTableExpandTableColumnRejectsNestedTableWithoutPayload(t *testing.T) {
	invalidNested := Value{kind: KindTable}
	row := mustRecord(t, RecordField{Name: "nested", Value: invalidNested})
	source, err := NewTable([]TableColumn{{Name: "nested"}}, []Value{row})
	if err != nil { t.Fatal(err) }

	result, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("expansion panicked on malformed nested table payload: %v", recovered)
		}
	}()
	materialized, err := result.table.Materialize(NewEvaluationContext(), 0)
	if err == nil {
		t.Fatalf("expected malformed nested table payload to fail, got %d rows", materialized.RowCount())
	}
	if !strings.Contains(err.Error(), "invalid table value") {
		t.Fatalf("error = %v, want invalid nested table diagnostic", err)
	}
}

// expandTableEOFWithAcceptedRowIterator models a nested Next call whose EOF
// result becomes stale because an accepted row is committed before the parent
// processes that result. This exercises the parent's EOF/row-publication
// boundary deterministically without concurrent access to the iterator.
type expandTableEOFWithAcceptedRowIterator struct {
	owner *expandTableColumnIterator
	row Value
	returnedEOF bool
	acceptedOnClose bool
}

func (it *expandTableEOFWithAcceptedRowIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.returnedEOF = true
	return Value{}, false, nil
}

func (it *expandTableEOFWithAcceptedRowIterator) Close() error {
	if !it.acceptedOnClose {
		it.acceptedOnClose = true
		it.owner.pendingNestedRow = it.row
		it.owner.pendingNestedState = "nested row accepted during EOF Close"
		it.owner.hasPendingNestedRow = true
	}
	return nil
}

func (it *expandTableEOFWithAcceptedRowIterator) tableIteratorCleanupPending() bool {
	return false
}

func TestExpandTableColumnPreservesAcceptedNestedRowWhenEOFBecomesStale(t *testing.T) {
	outer, err := RecordValue(
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "nested", Value: NullValue()},
	)
	if err != nil { t.Fatal(err) }
	nestedRow, err := RecordValue(RecordField{Name: "value", Value: TextValue("kept")})
	if err != nil { t.Fatal(err) }

	iterator := &expandTableColumnIterator{
		column: "nested",
		fields: []string{"value"},
		outputNames: []string{"value"},
		outerColumnCount: 2,
		pendingOuter: outer,
		pendingOuterState: "outer row accepted",
	}
	nested := &expandTableEOFWithAcceptedRowIterator{owner: iterator, row: nestedRow}
	iterator.nested = nested

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("Next() = (row=%v, ok=%v, err=%v), want one expanded row", row, ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("expanded id = %v, found=%t, err=%v; want 7", id, found, err)
	}
	value, found, err := row.FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.String() != "\"kept\"" {
		t.Fatalf("expanded value = %v, found=%t, err=%v; want kept", value, found, err)
	}
	if iterator.pendingOuter.Kind() != KindRecord {
		t.Fatalf("outer snapshot kind after accepted row = %d, want KindRecord", iterator.pendingOuter.Kind())
	}
	if iterator.hasPendingNestedRow {
		t.Fatal("accepted nested row remained pending after successful publication")
	}
	if err := iterator.Close(); err != nil { t.Fatal(err) }
}

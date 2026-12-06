package runtime

import "testing"

func TestStandardLibraryTableFillDown(t *testing.T) {
	source := `Table.ToRows(Table.FillDown(Table.FromRows({{1, "A"}, {null, null}, {2, null}, {null, "B"}}, {"id", "name"}), {"id", "name"}))`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "A"}, {1, "A"}, {2, "A"}, {2, "B"}}`
	if got != want {
		t.Fatalf("Table.FillDown = %s, want %s", got, want)
	}
}

func TestTableFillDownIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	rows := []Value{}
	for _, pair := range []struct{ id Value; name Value }{
		{NumberFromInt64(1), TextValue("one")},
		{NullValue(), NullValue()},
		{NumberFromInt64(3), NullValue()},
	} {
		row, err := RecordValue(RecordField{Name: "id", Value: pair.id}, RecordField{Name: "name", Value: pair.name})
		if err != nil { t.Fatal(err) }
		rows = append(rows, row)
	}
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"name", TypeName:"text", Optional:true}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableFillDown([]Value{TableValue(source), ListValue(TextValue("id"), TextValue("name"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "FillDown" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if materialized.RowCount() != 3 { t.Fatalf("pass %d row count = %d", pass, materialized.RowCount()) }
		got := materialized.Rows()[1].String()
		if got != `[id = 1, name = "one"]` { t.Fatalf("pass %d filled row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableFillDownRejectsInvalidColumns(t *testing.T) {
	for _, columns := range []Value{
		ListValue(),
		ListValue(TextValue("missing")),
		ListValue(TextValue("id"), TextValue("id")),
		ListValue(TextValue("")),
	} {
		table, err := NewTable([]TableColumn{{Name:"id", TypeName:"number"}}, nil)
		if err != nil { t.Fatal(err) }
		if _, err := tableFillDown([]Value{TableValue(table), columns}, NewEvaluationContext()); err == nil {
			t.Errorf("columns %s: expected validation error", columns.String())
		}
	}
}

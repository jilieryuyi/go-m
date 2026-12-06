package runtime

import "testing"

func TestStandardLibraryTableFillUp(t *testing.T) {
	source := `Table.ToRows(Table.FillUp(Table.FromRows({{null, "A"}, {null, null}, {2, null}, {null, "B"}, {null, null}}, {"id", "name"}), {"id", "name"}))`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{2, "A"}, {2, "B"}, {2, "B"}, {null, "B"}, {null, null}}`
	if got != want { t.Fatalf("Table.FillUp = %s, want %s", got, want) }
}

func TestTableFillUpIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	rows := []Value{}
	for _, pair := range []struct{ id, name Value }{
		{NullValue(), TextValue("first")},
		{NumberFromInt64(2), NullValue()},
		{NullValue(), NullValue()},
	} {
		row, err := RecordValue(RecordField{Name:"id", Value:pair.id}, RecordField{Name:"name", Value:pair.name})
		if err != nil { t.Fatal(err) }
		rows = append(rows, row)
	}
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"name", TypeName:"text"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableFillUp([]Value{TableValue(source), ListValue(TextValue("id"), TextValue("name"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "FillUp" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if got := materialized.Rows()[0].String(); got != `[id = 2, name = "first"]` { t.Fatalf("pass %d first row = %s", pass, got) }
		if got := materialized.Rows()[2].String(); got != `[id = null, name = null]` { t.Fatalf("pass %d last row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableFillUpRejectsInvalidColumns(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"id", TypeName:"number"}}, nil)
	if err != nil { t.Fatal(err) }
	for _, columns := range []Value{ListValue(), ListValue(TextValue("missing")), ListValue(TextValue("id"), TextValue("id")), ListValue(TextValue(""))} {
		if _, err := tableFillUp([]Value{TableValue(table), columns}, NewEvaluationContext()); err == nil {
			t.Errorf("columns %s: expected validation error", columns.String())
		}
	}
}

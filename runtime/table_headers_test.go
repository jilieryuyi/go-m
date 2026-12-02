package runtime

import "testing"

func TestStandardLibraryTablePromoteAndDemoteHeaders(t *testing.T) {
	tests := []struct{ source, want string }{
		{ `Table.ToRows(Table.PromoteHeaders(Table.FromRows({{"id", "name"}, {1, "Ada"}}, {"Column1", "Column2"})))`, `{{1, "Ada"}}` },
		{ `Table.ToRows(Table.DemoteHeaders(Table.FromRows({{1, "Ada"}}, {"id", "name"})))`, `{{"id", "name"}, {1, "Ada"}}` },
		{ `Table.ColumnNames(Table.PromoteHeaders(Table.FromRows({{1, true}, {2, false}}, {"a", "b"}), [PromoteAllScalars = true]))`, `{"1", "true"}` },
		{ `Table.ColumnNames(Table.PromoteHeaders(Table.FromRows({{1234.5}, {2}}, {"a"}), [PromoteAllScalars = true, Culture = "de-DE"]))`, `{"1.234,5"}` },
		{ `Table.ToRows(Table.PromoteHeaders(Table.FromRows({}, {"a", "b"})))`, `{}` },
	}
	for _, test := range tests {
		got := evalWithStandardLibrary(t, test.source).String()
		if got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) }
	}
}

func TestTablePromoteHeadersIsRepeatableAfterHeaderInspection(t *testing.T) {
	opens := 0
	rows := []Value{
		mustRecord(t, RecordField{Name:"c1", Value:TextValue("key")}, RecordField{Name:"c2", Value:TextValue("value")}),
		mustRecord(t, RecordField{Name:"c1", Value:NumberFromInt64(1)}, RecordField{Name:"c2", Value:TextValue("one")}),
	}
	source, err := NewLazyTable([]TableColumn{{Name:"c1"}, {Name:"c2"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tablePromoteHeaders([]Value{TableValue(source)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, _ := result.Table()
	if opens != 1 { t.Fatalf("header inspection opens = %d, want 1", opens) }
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "key" || got[1] != "value" { t.Fatalf("columns = %v", got) }
	if opens != 1 { t.Fatalf("planning should not reopen source: %d", opens) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if got := materialized.Rows()[0].String(); got != `[key = 1, value = "one"]` { t.Fatalf("pass %d row = %s", pass, got) }
	}
	if opens != 3 { t.Fatalf("total opens = %d, want 3", opens) }
}

func TestTableHeaderTransformsRejectInvalidInputs(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"a"}, {Name:"b"}}, []Value{
		mustRecord(t, RecordField{Name:"a", Value:TextValue("same")}, RecordField{Name:"b", Value:TextValue("same")}),
	})
	if err != nil { t.Fatal(err) }
	if _, err := tablePromoteHeaders([]Value{TableValue(table)}, NewEvaluationContext()); err == nil { t.Fatal("expected duplicate header error") }
	if _, err := tablePromoteHeaders([]Value{TableValue(table), NumberFromInt64(1)}, NewEvaluationContext()); err == nil { t.Fatal("expected options type error") }
	if _, err := tablePromoteHeaders([]Value{TableValue(table), mustRecord(t, RecordField{Name:"PromoteAllScalars", Value:TextValue("yes")})}, NewEvaluationContext()); err == nil { t.Fatal("expected option value error") }
	if _, err := tableDemoteHeaders([]Value{TextValue("not table")}, NewEvaluationContext()); err == nil { t.Fatal("expected table type error") }
}

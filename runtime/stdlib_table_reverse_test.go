package runtime

import "testing"

func TestStandardLibraryTableReverseRows(t *testing.T) {
	source := `Table.ToRecords(Table.ReverseRows(Table.FromRecords({[id = 1, name = "a"], [id = 2, name = "b"], [id = 3, name = "c"]})))`
	want := `{[id = 3, name = "c"], [id = 2, name = "b"], [id = 1, name = "a"]}`
	if got := evalWithStandardLibrary(t, source).String(); got != want {
		t.Fatalf("Table.ReverseRows = %s, want %s", got, want)
	}
}

func TestTableReverseRowsPreservesSchemaAndDoesNotMutateSource(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "value"}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("first")}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "value", Value: TextValue("second")}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	reversed, err := source.ReverseRows(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := reversed.ColumnNames(), []string{"id", "value"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("schema = %v, want %v", got, want)
	}
	if got, want := reversed.Rows()[0].String(), `[id = 2, value = "second"]`; got != want {
		t.Fatalf("first reversed row = %s, want %s", got, want)
	}
	if got, want := source.Rows()[0].String(), `[id = 1, value = "first"]`; got != want {
		t.Fatalf("source was mutated: first row = %s, want %s", got, want)
	}
	if got := reversed.Plan().Operation; got != "ReverseRows" {
		t.Fatalf("plan operation = %q, want ReverseRows", got)
	}
}

func TestTableReverseRowsRejectsNilTable(t *testing.T) {
	var table *Table
	if _, err := table.ReverseRows(NewEvaluationContext()); err == nil {
		t.Fatal("expected nil-table error")
	}
}

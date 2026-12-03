package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableExpandListColumn(t *testing.T) {
	source := `Table.ToRows(Table.ExpandListColumn(Table.FromRecords({[id=1, tags={"a", "b"}], [id=2, tags={}], [id=3, tags=null]}), "tags"))`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "a"}, {1, "b"}, {3, null}}`
	if got != want { t.Fatalf("Table.ExpandListColumn = %s, want %s", got, want) }
}

func TestTableExpandListColumnIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	row, err := RecordValue(RecordField{Name:"id", Value:NumberFromInt64(7)}, RecordField{Name:"items", Value:ListValue(TextValue("x"), TextValue("y"))})
	if err != nil { t.Fatal(err) }
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"items", TypeName:"list"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:[]Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "ExpandListColumn" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if materialized.RowCount() != 2 { t.Fatalf("pass %d row count = %d", pass, materialized.RowCount()) }
		if got := materialized.Rows()[1].String(); got != `[id = 7, items = "y"]` { t.Fatalf("pass %d second row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableExpandListColumnRejectsInvalidInputs(t *testing.T) {
	row, err := RecordValue(RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"items", Value:TextValue("not a list")})
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name:"id"}, {Name:"items"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	if _, err := tableExpandListColumn([]Value{TableValue(table), TextValue("missing")}, NewEvaluationContext()); err == nil {
		t.Fatal("expected missing-column validation error")
	}
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := result.Table()
	if _, err := expanded.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected non-list cell error")
	}
}


func TestTableExpandListColumnInfersItemType(t *testing.T) {
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	listType := semantic.Type{Kind:semantic.TypeList, Item:&textType}
	table, err := NewTable([]TableColumn{{Name:"items", TypeName:listType.String(), Type:&listType}}, nil)
	if err != nil { t.Fatal(err) }
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := result.Table()
	column := expanded.Columns()[0]
	if column.Type == nil || column.Type.String() != "text" || column.TypeName != "text" {
		t.Fatalf("expanded list item type = %#v", column)
	}
}

func TestTableExpandListColumnNullableListMakesItemNullable(t *testing.T) {
	textType := semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}
	listType := semantic.Type{Kind:semantic.TypeList, Item:&textType}
	nullableList := semantic.Type{Kind:semantic.TypeNullable, Item:&listType}
	table, err := NewTable([]TableColumn{{Name:"items", TypeName:nullableList.String(), Type:&nullableList}}, nil)
	if err != nil { t.Fatal(err) }
	result, err := tableExpandListColumn([]Value{TableValue(table), TextValue("items")}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := result.Table()
	column := expanded.Columns()[0]
	if column.Type == nil || column.Type.String() != "text?" {
		t.Fatalf("nullable expanded item type = %#v", column)
	}
}

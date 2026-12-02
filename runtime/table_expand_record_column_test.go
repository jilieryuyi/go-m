package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestStandardLibraryTableExpandRecordColumn(t *testing.T) {
	source := `Table.ToRows(Table.ExpandRecordColumn(Table.FromRecords({[id=1, info=[name="Ada", age=30]], [id=2, info=null]}), "info", {"name", "age"}, {"person", "years"}))`
	got := evalWithStandardLibrary(t, source).String()
	want := `{{1, "Ada", 30}, {2, null, null}}`
	if got != want { t.Fatalf("Table.ExpandRecordColumn = %s, want %s", got, want) }
}

func TestTableExpandRecordColumnIsLazyAndRepeatable(t *testing.T) {
	opens := 0
	nested, err := RecordValue(RecordField{Name:"label", Value:TextValue("one")})
	if err != nil { t.Fatal(err) }
	row, err := RecordValue(RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"data", Value:nested})
	if err != nil { t.Fatal(err) }
	source, err := NewLazyTable([]TableColumn{{Name:"id", TypeName:"number"}, {Name:"data", TypeName:"record"}}, func() (TableRowIterator, error) {
		opens++
		return &sliceTableIterator{rows:[]Value{row}}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableExpandRecordColumn([]Value{TableValue(source), TextValue("data"), ListValue(TextValue("label")), ListValue(TextValue("description"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	table, ok := result.Table()
	if !ok { t.Fatal("result is not a table") }
	if opens != 0 { t.Fatalf("source opened during planning: %d", opens) }
	if table.Plan().Operation != "ExpandRecordColumn" { t.Fatalf("plan = %q", table.Plan().Operation) }
	for pass := 0; pass < 2; pass++ {
		materialized, readErr := table.Materialize(NewEvaluationContext(), 0)
		if readErr != nil { t.Fatalf("pass %d: %v", pass, readErr) }
		if got := materialized.Rows()[0].String(); got != `[id = 1, description = "one"]` { t.Fatalf("pass %d row = %s", pass, got) }
	}
	if opens != 2 { t.Fatalf("source opens = %d, want 2", opens) }
}

func TestTableExpandRecordColumnRejectsInvalidArguments(t *testing.T) {
	nested, err := RecordValue(RecordField{Name:"x", Value:NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	row, err := RecordValue(RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"data", Value:nested})
	if err != nil { t.Fatal(err) }
	table, err := NewTable([]TableColumn{{Name:"id"}, {Name:"data"}}, []Value{row})
	if err != nil { t.Fatal(err) }
	tests := [][]Value{
		{TableValue(table), TextValue("missing"), ListValue(TextValue("x"))},
		{TableValue(table), TextValue("data"), ListValue()},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x"), TextValue("x"))},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x")), ListValue(TextValue("a"), TextValue("b"))},
		{TableValue(table), TextValue("data"), ListValue(TextValue("x")), ListValue(TextValue("id"))},
	}
	for _, args := range tests {
		if _, err := tableExpandRecordColumn(args, NewEvaluationContext()); err == nil { t.Errorf("args %v: expected validation error", args) }
	}
}

func TestTableExpandRecordColumnPreservesNestedFieldTypes(t *testing.T) {
	recordType := semantic.Type{Kind:semantic.TypeRecord, Fields:[]semantic.TypeField{
		{Name:"name", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"text"}},
		{Name:"age", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}},
	}}
	table, err := NewTable([]TableColumn{
		{Name:"id", TypeName:"number"},
		{Name:"profile", TypeName:recordType.String(), Type:&recordType},
	}, nil)
	if err != nil { t.Fatal(err) }
	result, err := tableExpandRecordColumn([]Value{TableValue(table), TextValue("profile"), ListValue(TextValue("name"), TextValue("age"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	expanded, _ := result.Table()
	columns := expanded.Columns()
	if len(columns) != 3 { t.Fatalf("columns = %#v", columns) }
	for i, want := range []string{"text?", "number?"} {
		if columns[i+1].Type == nil || columns[i+1].Type.String() != want {
			t.Errorf("column %q type = %#v, want %s", columns[i+1].Name, columns[i+1].Type, want)
		}
	}
}

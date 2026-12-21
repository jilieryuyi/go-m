package semantic

import "testing"

func TestExpandTableRecordColumnReplacesSourceAtItsPosition(t *testing.T) {
	source := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"ID", Type:primitive("number")},
		{Name:"Meta", Type:Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"Code", Type:primitive("text")},{Name:"Rank", Type:primitive("number"), Optional:true}}}},
		{Name:"Active", Type:primitive("logical")},
	}})}
	got, err := ExpandTableRecordColumn(source, "Meta", []string{"Code","Rank"}, []string{"MetaCode","MetaRank"})
	if err != nil { t.Fatal(err) }
	want := "table<record{ID: number, MetaCode: text, optional MetaRank: number, Active: logical}>"
	if got.String() != want { t.Fatalf("expanded schema = %s, want %s", got.String(), want) }
	if len(source.Row.Fields) != 3 || source.Row.Fields[1].Name != "Meta" { t.Fatal("record expansion mutated source") }
}

func TestExpandTableRecordColumnRejectsInvalidSelections(t *testing.T) {
	source := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"Meta", Type:Type{Kind:TypeRecord, Fields:[]TypeField{{Name:"Code", Type:primitive("text")}}}},
		{Name:"Code", Type:primitive("number")},
	}})}
	checks := []struct{name string; fields, names []string}{
		{"missing nested field", []string{"Missing"}, nil},
		{"output collision", []string{"Code"}, nil},
		{"duplicate nested field", []string{"Code","Code"}, nil},
		{"name count mismatch", []string{"Code"}, []string{"A","B"}},
	}
	for _, check := range checks {
		if _, err := ExpandTableRecordColumn(source, "Meta", check.fields, check.names); err == nil {
			t.Errorf("%s: expected error", check.name)
		}
	}
}

func TestExpandTableListColumnUsesElementType(t *testing.T) {
	source := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"Values", Type:Type{Kind:TypeList, Item:typePointer(primitive("number"))}},
	}})}
	got, err := ExpandTableListColumn(source, "Values")
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{Values: number}>" { t.Fatalf("expanded schema = %s", got.String()) }
}

func TestAddTableIndexColumnWithType(t *testing.T) {
	got, err := AddTableIndexColumnWithType(schemaFixture(), "Index", primitive("text"))
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, Name: text, optional Active: logical, Index: text}>" {
		t.Fatalf("index schema = %s", got.String())
	}
}

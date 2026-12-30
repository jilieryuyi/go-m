package semantic

import "testing"

func TestCombineTableSchemasBuildsUnionAndOptionalFields(t *testing.T) {
	first := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "ID", Type: primitive("number")},
		{Name: "Name", Type: primitive("text")},
	}})}
	second := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "ID", Type: primitive("number")},
		{Name: "Active", Type: primitive("logical")},
	}})}
	got, err := CombineTableSchemas([]Type{first, second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "table<record{ID: number, optional Name: text?, optional Active: logical?}>"
	if got.String() != want {
		t.Fatalf("schema = %s, want %s", got.String(), want)
	}
}

func TestCombineTableSchemasExplicitColumnsAndTypeWidening(t *testing.T) {
	first := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("number")},
	}})}
	second := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "Value", Type: primitive("text")},
	}})}
	got, err := CombineTableSchemas([]Type{first, second}, []string{"Value", "Missing"})
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "table<record{Value: any, optional Missing: any}>" {
		t.Fatalf("schema = %s", got.String())
	}
}

func TestCombineTableSchemasRejectsInvalidInputs(t *testing.T) {
	if _, err := CombineTableSchemas(nil, nil); err == nil {
		t.Fatal("expected empty table list error")
	}
	valid := Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord})}
	for _, columns := range [][]string{{"A", "A"}, {""}} {
		if _, err := CombineTableSchemas([]Type{valid}, columns); err == nil {
			t.Errorf("columns %v: expected error", columns)
		}
	}
	if _, err := CombineTableSchemas([]Type{UnknownType()}, nil); err == nil {
		t.Fatal("expected unknown input schema error")
	}
}

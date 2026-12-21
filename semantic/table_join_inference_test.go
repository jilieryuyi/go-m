package semantic

import "testing"

func TestNestedJoinTableSchemasPreservesBothRows(t *testing.T) {
	left := schemaFixture()
	right := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"ID", Type:primitive("number")},
		{Name:"Score", Type:primitive("number")},
	}})}
	got, err := NestedJoinTableSchemas(left, right, []string{"ID"}, []string{"ID"}, "Matches")
	if err != nil { t.Fatal(err) }
	want := "table<record{ID: number, Name: text, optional Active: logical, Matches: table<record{ID: number, Score: number}>}>"
	if got.String() != want { t.Fatalf("nested join schema = %s, want %s", got.String(), want) }
}

func TestJoinTableSchemasMergesFieldsAndCoalescesSameNamedKeys(t *testing.T) {
	left := schemaFixture()
	right := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"ID", Type:primitive("number")},
		{Name:"Score", Type:primitive("number")},
	}})}
	got, err := JoinTableSchemas(left, right, []string{"ID"}, []string{"ID"})
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, Name: text, optional Active: logical, Score: number}>" {
		t.Fatalf("join schema = %s", got.String())
	}
}

func TestJoinTableSchemasRejectsInvalidKeysAndCollisions(t *testing.T) {
	left := schemaFixture()
	right := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"ID", Type:primitive("number")},
		{Name:"Name", Type:primitive("text")},
	}})}
	checks := []struct{name string; leftKeys, rightKeys []string}{
		{"missing left key", []string{"Missing"}, []string{"ID"}},
		{"missing right key", []string{"ID"}, []string{"Missing"}},
		{"duplicate left key", []string{"ID","ID"}, []string{"ID","ID"}},
		{"key count mismatch", []string{"ID"}, []string{"ID","Name"}},
	}
	for _, check := range checks {
		if _, err := JoinTableSchemas(left, right, check.leftKeys, check.rightKeys); err == nil {
			t.Errorf("%s: expected error", check.name)
		}
	}
	if _, err := JoinTableSchemas(left, right, []string{"ID"}, []string{"ID"}); err == nil {
		t.Fatal("duplicate non-key output field should fail")
	}
}

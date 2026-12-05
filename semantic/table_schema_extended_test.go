package semantic

import "testing"

func TestReorderTableColumnsPreservesUnmentionedOrder(t *testing.T) {
	got, err := ReorderTableColumns(schemaFixture(), []string{"Name"})
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{Name: text, ID: number, optional Active: logical}>" {
		t.Fatalf("reordered schema = %s", got.String())
	}
}

func TestTransformTableColumnTypesPreservesMetadata(t *testing.T) {
	source := schemaFixture()
	source.Row.Open = true
	got, err := TransformTableColumnTypes(source, []TableColumnTypeChange{{Name:"Name", Type:primitive("number")}})
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, Name: number, optional Active: logical, ...}>" {
		t.Fatalf("transformed schema = %s", got.String())
	}
}

func TestTableColumnSchemaOperationsRejectDuplicateAndMissingNames(t *testing.T) {
	source := schemaFixture()
	if _, err := ReorderTableColumns(source, []string{"Name", "Name"}); err == nil { t.Fatal("duplicate reorder should fail") }
	if _, err := TransformTableColumnTypes(source, []TableColumnTypeChange{{Name:"Missing", Type:primitive("text")}}); err == nil { t.Fatal("missing transform should fail") }
}

func TestMissingFieldPolicies(t *testing.T) {
	for _, policy := range []string{"", "MissingField.Error"} {
		ignore, useNull, err := ApplyMissingFieldPolicy(policy)
		if err != nil || ignore || useNull { t.Fatalf("policy %q: %v %v %v", policy, ignore, useNull, err) }
	}
	ignore, useNull, err := ApplyMissingFieldPolicy("MissingField.Ignore")
	if err != nil || !ignore || useNull { t.Fatalf("Ignore policy: %v %v %v", ignore, useNull, err) }
	ignore, useNull, err = ApplyMissingFieldPolicy("MissingField.UseNull")
	if err != nil || ignore || !useNull { t.Fatalf("UseNull policy: %v %v %v", ignore, useNull, err) }
	if _, _, err := ApplyMissingFieldPolicy("MissingField.Unknown"); err == nil { t.Fatal("unknown policy should fail") }
}

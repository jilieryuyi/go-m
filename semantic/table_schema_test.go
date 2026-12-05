package semantic

import (
	"reflect"
	"testing"
)

func schemaFixture() Type {
	return Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"ID", Type:primitive("number")},
		{Name:"Name", Type:primitive("text")},
		{Name:"Active", Type:primitive("logical"), Optional:true},
	}})}
}

func TestSelectTableColumnsPreservesRequestedOrderAndFieldContracts(t *testing.T) {
	source := schemaFixture()
	got, err := SelectTableColumns(source, []string{"Name", "Active"})
	if err != nil { t.Fatal(err) }
	want := Type{Kind:TypeTable, Row:typePointer(Type{Kind:TypeRecord, Fields:[]TypeField{
		{Name:"Name", Type:primitive("text")},
		{Name:"Active", Type:primitive("logical"), Optional:true},
	}})}
	if !reflect.DeepEqual(got, want) { t.Fatalf("selected schema = %#v, want %#v", got, want) }
	// Returned graphs must not alias the caller's source graph.
	got.Row.Fields[0].Type.Name = "changed"
	if source.Row.Fields[1].Type.Name != "text" { t.Fatal("selection mutated source schema") }
}

func TestRemoveTableColumnsPreservesRemainingOrderAndOpenFlag(t *testing.T) {
	source := schemaFixture()
	source.Row.Open = true
	got, err := RemoveTableColumns(source, []string{"Name"})
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, optional Active: logical, ...}>" {
		t.Fatalf("removed schema = %s", got.String())
	}
}

func TestRenameTableColumnsPreservesFieldMetadataAndRejectsCollision(t *testing.T) {
	source := schemaFixture()
	got, err := RenameTableColumns(source, [][2]string{{"Name", "Label"}})
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, Label: text, optional Active: logical}>" {
		t.Fatalf("renamed schema = %s", got.String())
	}
	if _, err := RenameTableColumns(source, [][2]string{{"Name", "ID"}}); err == nil {
		t.Fatal("rename collision should fail")
	}
	if source.Row.Fields[1].Name != "Name" { t.Fatal("failed rename mutated source") }
}

func TestAddTableColumnAddsRequiredTypedFieldWithoutMutation(t *testing.T) {
	source := schemaFixture()
	got, err := AddTableColumn(source, "Score", primitive("number"))
	if err != nil { t.Fatal(err) }
	if got.String() != "table<record{ID: number, Name: text, optional Active: logical, Score: number}>" {
		t.Fatalf("added schema = %s", got.String())
	}
	if len(source.Row.Fields) != 3 { t.Fatal("AddTableColumn mutated source schema") }
}

func TestTableSchemaTransformationsAreAtomicOnErrors(t *testing.T) {
	source := schemaFixture()
	before := cloneType(source)
	checks := []struct{name string; run func() (Type,error)}{
		{"select missing", func()(Type,error){return SelectTableColumns(source, []string{"ID","Missing"})}},
		{"select duplicate", func()(Type,error){return SelectTableColumns(source, []string{"ID","ID"})}},
		{"remove missing", func()(Type,error){return RemoveTableColumns(source, []string{"Missing"})}},
		{"remove duplicate", func()(Type,error){return RemoveTableColumns(source, []string{"ID","ID"})}},
		{"rename missing", func()(Type,error){return RenameTableColumns(source, [][2]string{{"Missing","X"}})}},
		{"rename duplicate source", func()(Type,error){return RenameTableColumns(source, [][2]string{{"ID","A"},{"ID","B"}})}},
		{"add duplicate", func()(Type,error){return AddTableColumn(source, "ID", primitive("text"))}},
	}
	for _, check := range checks {
		if _, err := check.run(); err == nil { t.Errorf("%s: expected error", check.name) }
		if !reflect.DeepEqual(source, before) { t.Fatalf("%s mutated input schema", check.name) }
	}
}

func TestTableSchemaTransformationsRequireKnownRecordRows(t *testing.T) {
	unknown := Type{Kind:TypeTable, Row:typePointer(UnknownType())}
	if _, err := SelectTableColumns(unknown, []string{"A"}); err == nil {
		t.Fatal("unknown row shape should not be projected")
	}
}

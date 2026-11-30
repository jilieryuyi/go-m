package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryAdvancedRecordFunctions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Record.ReorderFields([a = 1, b = 2, c = 3], {"c", "a"})`, `[c = 3, b = 2, a = 1]`},
		{`Record.ReorderFields([a = 1, b = 2], {"missing", "a"}, MissingField.Ignore)`, `[a = 1, b = 2]`},
		{`Record.ReorderFields([a = 1], {"missing"}, MissingField.UseNull)`, `[a = 1, missing = null]`},
		{`Record.ReorderFields([customer = 3, first = "Paul", phone = "543", purchase = "Rod"], {"purchase", "last", "first"}, MissingField.UseNull)`, `[customer = 3, purchase = "Rod", phone = "543", last = null, first = "Paul"]`},
		{`Record.TransformFields([a = 1, b = 2], {"a", each _ + 10})`, `[a = 11, b = 2]`},
		{`Record.TransformFields([a = 1, b = 2], {{"a", each _ * 2}, {"b", each _ + 1}})`, `[a = 2, b = 3]`},
	}
	if got := evalWithStandardLibrary(t, `Record.TransformFields([a = 1], {{"missing", each _}}, MissingField.UseNull)`).String(); got != `[a = 1, missing = null]` { t.Errorf("UseNull transform = %s", got) }
	for _, test := range tests { if got := evalWithStandardLibrary(t, test.source).String(); got != test.want { t.Errorf("%s = %s, want %s", test.source, got, test.want) } }
}

func TestStandardLibraryRecordToTableAndFromTable(t *testing.T) {
	value := evalWithStandardLibrary(t, `Record.ToTable([a = 1, b = "two"])`)
	table, ok := value.Table(); if !ok { t.Fatal("Record.ToTable did not return a table") }
	if got := table.ColumnNames(); len(got) != 2 || got[0] != "Name" || got[1] != "Value" { t.Fatalf("columns = %v", got) }
	if table.RowCount() != 2 { t.Fatalf("rows = %d, want 2", table.RowCount()) }
	roundTrip := evalWithStandardLibrary(t, `Record.FromTable(Record.ToTable([a = 1, b = "two"]))`)
	if got := roundTrip.String(); got != `[a = 1, b = "two"]` { t.Fatalf("round trip = %s", got) }
}

func TestStandardLibraryAdvancedRecordFunctionsRejectInvalidInput(t *testing.T) {
	for _, source := range []string{
		`Record.ReorderFields([a = 1], {"missing"})`,
		`Record.ReorderFields([a = 1], {"a", "a"})`,
		`Record.TransformFields([a = 1], {{"missing", each _}})`,
		`Record.TransformFields([a = 1], {{"a", 1}})`,
	} {
		program, diagnostics := parser.Parse(source); if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil); if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Errorf("%s: expected error", source) }
	}
}

func TestStandardLibraryRecordFromTableRejectsDuplicateNames(t *testing.T) {
	rows := make([]Value, 2)
	for i := range rows { row, err := RecordValue(RecordField{Name:"Name", Value:TextValue("same")}, RecordField{Name:"Value", Value:NumberFromInt64(int64(i))}); if err != nil { t.Fatal(err) }; rows[i] = row }
	table, err := NewTable([]TableColumn{{Name:"Name"}, {Name:"Value"}}, rows); if err != nil { t.Fatal(err) }
	modules, err := NewStandardLibrary(); if err != nil { t.Fatal(err) }; record, _ := modules["Record"].Field("FromTable"); callable, ok := record.Function(); if !ok { t.Fatal("Record.FromTable function not found") }
	if native, ok := callable.(*NativeFunction); ok { if _, err := native.Invoke([]Value{TableValue(table)}, NewEvaluationContext()); err == nil { t.Fatal("expected duplicate field error") } }
}


func TestStandardLibraryRecordFieldInspectionAndListConversion(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Record.FieldCount([a = 1, b = 2, c = 3])`, `3`},
		{`Record.FieldCount([])`, `0`},
		{`Record.FieldValues([A = 1, B = 2, C = 3])`, `{1, 2, 3}`},
		{`Record.ToList([A = 1, B = 2, C = 3])`, `{1, 2, 3}`},
		{`Record.FromList({1, "Bob", "123-4567"}, {"CustomerID", "Name", "Phone"})`, `[CustomerID = 1, Name = "Bob", Phone = "123-4567"]`},
		{`Record.FromList({1, "Bob"}, type [CustomerID = number, Name = text])`, `[CustomerID = 1, Name = "Bob"]`},
		{`Record.FromList({}, {})`, `[]`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryRecordFromListRejectsInvalidFields(t *testing.T) {
	for _, source := range []string{
		`Record.FromList({1}, {"a", "b"})`,
		`Record.FromList({1, 2}, {"a"})`,
		`Record.FromList({1, 2}, {"a", "a"})`,
		`Record.FromList({1}, {1})`,
		`Record.FromList({1}, type number)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

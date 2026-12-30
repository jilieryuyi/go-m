package runtime

import (
	"strings"
	"testing"
)

// TestNewTableNormalizesEveryInputRowInOrder verifies that the constructor
// consumes every supplied row and preserves input order while normalizing
// record fields into schema order.
func TestNewTableNormalizesEveryInputRowInOrder(t *testing.T) {
	rows := []Value{
		mustRecord(t,
			RecordField{Name: "name", Value: TextValue("first")},
			RecordField{Name: "id", Value: NumberFromInt64(1)},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "name", Value: TextValue("second")},
		),
	}
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, rows)
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	if got := table.RowCount(); got != len(rows) {
		t.Fatalf("row count = %d, want %d", got, len(rows))
	}

	for i, want := range []struct {
		id   string
		name string
	}{
		{id: "1", name: "first"},
		{id: "2", name: "second"},
	} {
		fields, materialized := table.rows[i].recordFieldsView()
		if !materialized || len(fields) != 2 || fields[0].Name != "id" || fields[1].Name != "name" {
			t.Fatalf("row %d normalized fields = %#v, materialized=%t; want schema order [id name]", i, fields, materialized)
		}
		id, foundID, err := table.rows[i].FieldWithContext("id", NewEvaluationContext())
		if err != nil || !foundID || id.String() != want.id {
			t.Fatalf("row %d id = %v, found=%t, err=%v; want %s", i, id, foundID, err, want.id)
		}
		name, foundName, err := table.rows[i].FieldWithContext("name", NewEvaluationContext())
		gotName, isText := name.Text()
		if err != nil || !foundName || !isText || gotName != want.name {
			t.Fatalf("row %d name = %v, found=%t, err=%v; want %q", i, name, foundName, err, want.name)
		}
	}
}

func TestNewTableNormalizesOmittedOptionalColumnsToNull(t *testing.T) {
	input := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	table, err := NewTable([]TableColumn{
		{Name: "id"},
		{Name: "label", Optional: true},
	}, []Value{input})
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}
	if table.RowCount() != 1 {
		t.Fatalf("row count = %d, want 1", table.RowCount())
	}
	fields, materialized := table.rows[0].recordFieldsView()
	if !materialized || len(fields) != 2 {
		t.Fatalf("normalized row fields = %#v, materialized=%t; want two materialized fields", fields, materialized)
	}
	if fields[0].Name != "id" || fields[1].Name != "label" {
		t.Fatalf("normalized field order = [%q %q], want [id label]", fields[0].Name, fields[1].Name)
	}
	if fields[1].Value.Kind() != KindNull {
		t.Fatalf("omitted optional field kind = %v, want null", fields[1].Value.Kind())
	}
	if originalFields, ok := input.recordFieldsView(); !ok || len(originalFields) != 1 || originalFields[0].Name != "id" {
		t.Fatalf("constructor mutated caller-owned input record: %#v", originalFields)
	}
}

func TestNewTableRejectsMissingRequiredColumn(t *testing.T) {
	input := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	_, err := NewTable([]TableColumn{
		{Name: "id"},
		{Name: "label"},
	}, []Value{input})
	if err == nil {
		t.Fatal("NewTable unexpectedly accepted a row missing required column label")
	}
	if !strings.Contains(err.Error(), "missing required column") || !strings.Contains(err.Error(), "label") {
		t.Fatalf("NewTable error = %v, want missing required column label", err)
	}
}

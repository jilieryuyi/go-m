package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

// Optional controls whether a row may omit a field. It does not make an
// explicitly supplied null conform to a non-nullable declared field type.
func TestNewTableOptionalTypedColumnDistinguishesOmissionFromExplicitNull(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	columns := []TableColumn{
		{Name: "id", Type: &numberType},
		{Name: "note", Type: &numberType, Optional: true},
	}

	omitted, err := NewTable(columns, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatalf("NewTable with omitted optional field: %v", err)
	}
	note, found, err := omitted.rows[0].FieldWithContext("note", NewEvaluationContext())
	if err != nil || !found || note.Kind() != KindNull {
		t.Fatalf("normalized omitted note = %v, found=%t, err=%v; want present null", note, found, err)
	}

	_, err = NewTable(columns, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "note", Value: NullValue()},
		),
	})
	if err == nil {
		t.Fatal("NewTable accepted explicit null for an optional but non-nullable number column")
	}
}

func TestNewTableAcceptsExplicitNullForNullableTypedColumn(t *testing.T) {
	nullableNumber := semantic.NullableType(semantic.Type{
		Kind: semantic.TypePrimitive,
		Name: "number",
	})
	table, err := NewTable([]TableColumn{{Name: "value", Type: &nullableNumber}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: NullValue()}),
	})
	if err != nil {
		t.Fatalf("NewTable with nullable number and explicit null: %v", err)
	}
	value, found, err := table.rows[0].FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("normalized value = %v, found=%t, err=%v; want present null", value, found, err)
	}
}

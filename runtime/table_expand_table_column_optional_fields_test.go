package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestExpandTableColumnUsesNestedRowOptionalityAtRuntime(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "required", Type: textType},
		{Name: "optional", Type: numberType, Optional: true},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{
		{Name: "required", TypeName: "text", Type: &textType},
		{Name: "optional", TypeName: "number", Type: &numberType, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "required", Value: TextValue("present")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{
		{Name: "nested", TypeName: nestedType.String(), Type: &nestedType},
	}, []Value{
		mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableExpandTableColumn([]Value{
		TableValue(source),
		TextValue("nested"),
		ListValue(TextValue("required"), TextValue("optional")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := value.Table()
	columns := result.Columns()
	if len(columns) != 2 || columns[1].Name != "optional" || columns[1].Type == nil ||
		columns[1].Type.String() != "number" || !columns[1].Optional {
		t.Fatalf("expanded optional column schema = %#v; want optional number", columns)
	}
	rows, err := result.ToRecords().ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("expanded rows = %d, want 1", len(rows))
	}
	optional, found, err := rows[0].FieldWithContext("optional", NewEvaluationContext())
	if err != nil || !found || optional.Kind() != KindNull {
		t.Fatalf("optional field = %v, found=%t, err=%v; want null", optional, found, err)
	}
}

func TestExpandTableColumnRejectsMissingRequiredNestedField(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "required", Type: textType},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{{Name: "required", TypeName: "text", Type: &textType}}, []Value{
		mustRecord(t, RecordField{Name: "other", Value: TextValue("wrong")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "nested", TypeName: nestedType.String(), Type: &nestedType}}, []Value{
		mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("required")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := value.Table()
	_, err = result.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "nested row is missing field") {
		t.Fatalf("materialization error = %v; want missing required nested field", err)
	}
}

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
	// The nested table is built lazily because the strict constructor rejects
	// an unknown row field before expansion can observe it. The physical row
	// deliberately omits the requested "required" field.
	nestedIterator := &expandTableSingleRowIterator{
		row: mustRecord(t, RecordField{Name: "other", Value: TextValue("wrong")}),
	}
	nested, err := NewLazyTable([]TableColumn{{Name: "other", TypeName: "text", Type: &textType}}, func() (TableRowIterator, error) {
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The outer column is deliberately untyped: a declared table<record{...}>
	// type would be rejected by the strict constructor before Expand runs, and
	// the missing-required-field rejection is what this test covers.
	source, err := NewTable([]TableColumn{{Name: "nested"}}, []Value{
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

func TestExpandTableColumnKeepsNullableAndOptionalFieldMetadataIndependent(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableText := semantic.NullableType(textType)
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "nullableRequired", Type: nullableText},
		{Name: "optionalRequiredType", Type: numberType, Optional: true},
		{Name: "optionalNullable", Type: nullableText, Optional: true},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{
		{Name: "nullableRequired", Type: &nullableText},
		{Name: "optionalRequiredType", Type: &numberType, Optional: true},
		{Name: "optionalNullable", Type: &nullableText, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "nullableRequired", Value: NullValue()},
			RecordField{Name: "optionalNullable", Value: TextValue("present")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{
		{Name: "nested", Type: &nestedType},
	}, []Value{
		mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableExpandTableColumn([]Value{
		TableValue(source),
		TextValue("nested"),
		ListValue(TextValue("nullableRequired"), TextValue("optionalRequiredType"), TextValue("optionalNullable")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	columns := expanded.Columns()
	if len(columns) != 3 {
		t.Fatalf("expanded columns = %#v", columns)
	}
	want := []struct {
		name     string
		typeName string
		optional bool
	}{
		{"nullableRequired", "text?", false},
		{"optionalRequiredType", "number", true},
		{"optionalNullable", "text?", true},
	}
	for i, expected := range want {
		column := columns[i]
		if column.Name != expected.name || column.Type == nil ||
			column.Type.String() != expected.typeName || column.TypeName != expected.typeName ||
			column.Optional != expected.optional {
			t.Fatalf("expanded column[%d] = %#v; want %s %s optional=%v",
				i, column, expected.name, expected.typeName, expected.optional)
		}
	}

	materialized, err := expanded.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	row := materialized.Rows()[0]
	nullable, found, err := row.FieldWithContext("nullableRequired", NewEvaluationContext())
	if err != nil || !found || nullable.Kind() != KindNull {
		t.Fatalf("required nullable value=%v found=%t err=%v", nullable, found, err)
	}
	optional, found, err := row.FieldWithContext("optionalRequiredType", NewEvaluationContext())
	if err != nil || !found || optional.Kind() != KindNull {
		t.Fatalf("optional absent value=%v found=%t err=%v", optional, found, err)
	}
}

func TestExpandTableColumnSkipsRowsMissingOptionalNestedColumn(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "value", Type: textType},
	}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	nested, err := NewTable([]TableColumn{{Name: "value", Type: &textType}}, []Value{
		mustRecord(t, RecordField{Name: "value", Value: TextValue("present")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "nested", Type: &nestedType, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "nested", Value: TableValue(nested)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := value.Table()
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("rows=%d, want 1", materialized.RowCount())
	}
	if got := materialized.Rows()[0].String(); got != `[id = 1, value = "present"]` {
		t.Fatalf("expanded row = %s", got)
	}
}

func TestExpandTableColumnStillRejectsMissingRequiredNestedColumn(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	rowType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{{Name: "value", Type: textType}}}
	nestedType := semantic.Type{Kind: semantic.TypeTable, Row: &rowType}
	// The strict constructor rejects a row that omits the required column, so
	// the source is lazy: materialization is what observes the omission.
	sourceIterator := &expandTableSingleRowIterator{row: mustRecord(t)}
	source, err := NewLazyTable([]TableColumn{{Name: "nested", Type: &nestedType}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	value, err := tableExpandTableColumn([]Value{
		TableValue(source), TextValue("nested"), ListValue(TextValue("value")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := value.Table()
	if _, err := result.Materialize(NewEvaluationContext(), 0); err == nil {
		t.Fatal("expected missing required nested column error")
	}
}

func TestExpandTableColumnMissingRequiredNestedFieldClosesBothIterators(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	// The physical nested row intentionally omits the requested "required"
	// field. Expansion must fail and release both cursors.
	nestedIterator := &expandTableSingleRowIterator{
		row: mustRecord(t, RecordField{Name: "other", Value: TextValue("wrong")}),
	}
	nested, err := NewLazyTable([]TableColumn{
		{Name: "other", TypeName: textType.String(), Type: &textType},
	}, func() (TableRowIterator, error) {
		return nestedIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	outerIterator := &expandTableSingleRowIterator{
		row: mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)}),
	}
	outer, err := NewLazyTable([]TableColumn{
		{Name: "nested"},
	}, func() (TableRowIterator, error) {
		return outerIterator, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	value, err := tableExpandTableColumn([]Value{
		TableValue(outer), TextValue("nested"), ListValue(TextValue("required")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	expanded, _ := value.Table()
	iterator, err := expanded.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, err := iterator.Next(NewEvaluationContext())
	if ok || err == nil || !strings.Contains(err.Error(), `nested row is missing field "required"`) {
		t.Fatalf("Next() = (ok=%v, err=%v); want missing required nested field error", ok, err)
	}
	if nestedIterator.closed != 1 || outerIterator.closed != 1 {
		t.Fatalf("iterator close counts nested=%d outer=%d; want exactly once each", nestedIterator.closed, outerIterator.closed)
	}
	if closeErr := iterator.Close(); !strings.Contains(closeErr.Error(), `nested row is missing field "required"`) {
		t.Fatalf("Close() = %v; want replayed terminal missing-field error", closeErr)
	}
	if nestedIterator.closed != 1 || outerIterator.closed != 1 {
		t.Fatalf("repeated Close changed counts nested=%d outer=%d", nestedIterator.closed, outerIterator.closed)
	}
}

func TestExpandedFieldTypeSurvivesSelectAndTransformColumns(t *testing.T) {
	value := evalWithStandardLibrary(t, `Table.TransformColumns(
		Table.SelectColumns(
			Table.ExpandTableColumn(
				Table.FromRecords({
					[id = 1, nested = Table.FromRecords({[value = 7]})]
				}),
				"nested",
				{"value"}
			),
			{"id", "value"}
		),
		{{"value", each _, type number}}
	)`)
	table, ok := value.Table()
	if !ok {
		t.Fatalf("result kind=%d; want table", value.Kind())
	}
	columns := table.Columns()
	if len(columns) != 2 || columns[0].Name != "id" || columns[1].Name != "value" {
		t.Fatalf("pipeline columns=%#v; want id, value", columns)
	}
	if columns[1].Type == nil || columns[1].Type.String() != "number" || columns[1].TypeName != "number" || columns[1].Optional {
		t.Fatalf("transformed expanded column=%#v; want required number", columns[1])
	}
	materialized, err := table.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.RowCount() != 1 {
		t.Fatalf("pipeline rows=%d; want 1", materialized.RowCount())
	}
	cell, found, err := materialized.Rows()[0].FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || cell.String() != "7" {
		t.Fatalf("transformed value=%v found=%v err=%v; want 7", cell, found, err)
	}
}

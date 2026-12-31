package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMultiLevelNestedJoinExpandPreservesNullableOptionalSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.NullableType(number)
	nullableText := semantic.NullableType(textType)

	base, err := NewTable([]TableColumn{
		{Name: "id", Type: &nullableNumber, TypeName: nullableNumber.String(), Optional: true},
		{Name: "region", Type: &nullableText, TypeName: nullableText.String(), Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "region", Value: TextValue("North")}),
	})
	if err != nil { t.Fatal(err) }
	orders, err := NewTable([]TableColumn{
		{Name: "customerId", Type: &nullableNumber, TypeName: nullableNumber.String(), Optional: true},
		{Name: "amount", Type: &nullableNumber, TypeName: nullableNumber.String(), Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "customerId", Value: NumberFromInt64(1)},
			RecordField{Name: "amount", Value: NumberFromInt64(10)}),
	})
	if err != nil { t.Fatal(err) }
	tags, err := NewTable([]TableColumn{
		{Name: "customerId", Type: &nullableNumber, TypeName: nullableNumber.String(), Optional: true},
		{Name: "tag", Type: &nullableText, TypeName: nullableText.String(), Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "customerId", Value: NumberFromInt64(1)},
			RecordField{Name: "tag", Value: TextValue("A")}),
	})
	if err != nil { t.Fatal(err) }

	first, err := base.NestedJoin(NewEvaluationContext(), orders,
		[]string{"id"}, []string{"customerId"}, "orders", JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	second, err := first.NestedJoin(NewEvaluationContext(), tags,
		[]string{"id"}, []string{"customerId"}, "tags", JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }

	// Expanding one nested table must not erase or rewrite the other nested
	// table's declared row metadata.
	firstExpanded, err := second.ExpandTableColumn(NewEvaluationContext(),
		"orders", []string{"amount"}, []string{"amount"})
	if err != nil { t.Fatal(err) }
	columns := firstExpanded.Columns()
	if len(columns) != 4 { t.Fatalf("first expansion columns=%#v", columns) }
	assertColumn := func(column TableColumn, name, typeName string, optional bool) {
		t.Helper()
		if column.Name != name || column.Type == nil || column.Type.String() != typeName ||
			column.TypeName != typeName || column.Optional != optional {
			t.Fatalf("column=%#v; want %s %s optional=%v", column, name, typeName, optional)
		}
	}
	assertColumn(columns[0], "id", nullableNumber.String(), true)
	assertColumn(columns[1], "region", nullableText.String(), true)
	assertColumn(columns[2], "amount", nullableNumber.String(), true)
	if columns[3].Name != "tags" || columns[3].Type == nil ||
		columns[3].Type.Kind != semantic.TypeTable || columns[3].Type.Row == nil {
		t.Fatalf("remaining nested tags column lost table row schema: %#v", columns[3])
	}
	tagFields := columns[3].Type.Row.Fields
	if len(tagFields) != 2 || tagFields[0].Name != "customerId" ||
		tagFields[0].Type.String() != nullableNumber.String() || !tagFields[0].Optional ||
		tagFields[1].Name != "tag" || tagFields[1].Type.String() != nullableText.String() ||
		!tagFields[1].Optional {
		t.Fatalf("remaining tags row schema=%#v", tagFields)
	}

	secondExpanded, err := firstExpanded.ExpandTableColumn(NewEvaluationContext(),
		"tags", []string{"tag"}, []string{"tag"})
	if err != nil { t.Fatal(err) }
	finalColumns := secondExpanded.Columns()
	if len(finalColumns) != 4 { t.Fatalf("second expansion columns=%#v", finalColumns) }
	assertColumn(finalColumns[0], "id", nullableNumber.String(), true)
	assertColumn(finalColumns[1], "region", nullableText.String(), true)
	assertColumn(finalColumns[2], "amount", nullableNumber.String(), true)
	assertColumn(finalColumns[3], "tag", nullableText.String(), true)
	if secondExpanded.RowCount() != 1 { t.Fatalf("rows=%d, want 1", secondExpanded.RowCount()) }
}

package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestEagerExpandRecordColumnMatchesLazyOperator(t *testing.T) {
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		{Name: "count", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}, Optional: true},
	}}
	nullableRecordType := semantic.Type{Kind: semantic.TypeNullable, Item: &recordType}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "payload", TypeName: typeNameForTest(nullableRecordType), Type: &nullableRecordType},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "payload", Value: mustRecord(t,
				RecordField{Name: "label", Value: TextValue("one")},
				RecordField{Name: "count", Value: NumberFromInt64(1)},
			)},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(2)},
			RecordField{Name: "payload", Value: NullValue()},
		),
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(3)},
			RecordField{Name: "payload", Value: mustRecord(t,
				RecordField{Name: "label", Value: TextValue("three")},
			)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	eager, err := source.ExpandRecordColumn(NewEvaluationContext(), "payload", []string{"label", "count"}, []string{"name", "amount"})
	if err != nil {
		t.Fatal(err)
	}
	lazyValue, err := tableExpandRecordColumn([]Value{
		TableValue(source), TextValue("payload"),
		ListValue(TextValue("label"), TextValue("count")),
		ListValue(TextValue("name"), TextValue("amount")),
	}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	lazy, _ := lazyValue.Table()
	materialized, err := lazy.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if eager.RowCount() != materialized.RowCount() || len(eager.Columns()) != len(materialized.Columns()) {
		t.Fatalf("eager/lazy shape differs: eager=%d/%v lazy=%d/%v", eager.RowCount(), eager.Columns(), materialized.RowCount(), materialized.Columns())
	}
	for i := range eager.Rows() {
		if eager.Rows()[i].String() != materialized.Rows()[i].String() {
			t.Fatalf("row %d differs: eager=%s lazy=%s", i, eager.Rows()[i], materialized.Rows()[i])
		}
	}
	if got := eager.Columns()[1].Type; got == nil || got.String() != "text?" {
		t.Fatalf("expanded text type = %#v", got)
	}
	if got := eager.Columns()[2]; got.Type == nil || got.Type.String() != "number?" || !got.Optional {
		t.Fatalf("expanded optional column = %#v", got)
	}
	missingOptional, found, err := eager.Rows()[2].FieldWithContext("amount", NewEvaluationContext())
	if err != nil || !found || missingOptional.Kind() != KindNull {
		t.Fatalf("missing optional field = %v, found=%v, err=%v; want null", missingOptional, found, err)
	}
}

func TestEagerExpandListColumnMatchesLazyNullAndEmptySemantics(t *testing.T) {
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "items", TypeName: "list"},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "items", Value: ListValue(TextValue("a"), TextValue("b"))}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "items", Value: NullValue()}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(3)}, RecordField{Name: "items", Value: ListValue()}),
	})
	if err != nil {
		t.Fatal(err)
	}
	eager, err := source.ExpandListColumn(NewEvaluationContext(), "items")
	if err != nil {
		t.Fatal(err)
	}
	lazyValue, err := tableExpandListColumn([]Value{TableValue(source), TextValue("items")}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	lazy, _ := lazyValue.Table()
	materialized, err := lazy.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if eager.RowCount() != 3 || eager.RowCount() != materialized.RowCount() {
		t.Fatalf("row counts eager=%d lazy=%d, want 3", eager.RowCount(), materialized.RowCount())
	}
	for i := range eager.Rows() {
		if eager.Rows()[i].String() != materialized.Rows()[i].String() {
			t.Fatalf("row %d differs: eager=%s lazy=%s", i, eager.Rows()[i], materialized.Rows()[i])
		}
	}
}

func TestEagerExpandRecordColumnPreservesDeclaredSchemaForEmptyOuterTable(t *testing.T) {
	recordType := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "label", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}},
		{Name: "amount", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}, Optional: true},
	}}
	nullableRecord := semantic.Type{Kind: semantic.TypeNullable, Item: &recordType}
	source, err := NewTable([]TableColumn{
		{Name: "payload", TypeName: nullableRecord.String(), Type: &nullableRecord},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.ExpandRecordColumn(NewEvaluationContext(), "payload", []string{"label", "amount"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	if len(columns) != 2 {
		t.Fatalf("columns = %#v", columns)
	}
	if columns[0].Type == nil || columns[0].Type.String() != "text?" {
		t.Errorf("label type = %#v, want text?", columns[0].Type)
	}
	if columns[1].Type == nil || columns[1].Type.String() != "number?" || !columns[1].Optional {
		t.Errorf("amount column = %#v, want optional number?", columns[1])
	}
}

func typeNameForTest(value semantic.Type) string { return value.String() }

package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestJoinOuterSchemaMarksNullableTypesAndTypeNames(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left, err := NewTable(
		[]TableColumn{{Name: "id", TypeName: "number", Type: &number}, {Name: "leftValue", TypeName: "number", Type: &number}},
		[]Value{
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "leftValue", Value: NumberFromInt64(10)}),
			mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "leftValue", Value: NumberFromInt64(20)}),
		},
	)
	if err != nil { t.Fatal(err) }
	right, err := NewTable(
		[]TableColumn{{Name: "rightId", TypeName: "number", Type: &number}, {Name: "rightValue", TypeName: "number", Type: &number}},
		[]Value{mustRecord(t, RecordField{Name: "rightId", Value: NumberFromInt64(1)}, RecordField{Name: "rightValue", Value: NumberFromInt64(100)})},
	)
	if err != nil { t.Fatal(err) }

	joined, err := left.JoinLazy(right, []string{"id"}, []string{"rightId"}, JoinKindLeftOuter)
	if err != nil { t.Fatal(err) }
	columns := joined.Columns()
	for _, name := range []string{"rightId", "rightValue"} {
		index := tableColumnIndex(columns, name)
		if index < 0 || columns[index].Type == nil || columns[index].Type.String() != "number?" || columns[index].TypeName != "number?" {
			t.Fatalf("left outer column %q metadata = %#v", name, columns[index])
		}
	}
	materialized, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	value, found, err := materialized.rows[1].FieldWithContext("rightValue", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("unmatched right value = %v, found=%v, err=%v", value, found, err)
	}

	full, err := left.JoinLazy(right, []string{"id"}, []string{"rightId"}, JoinKindFullOuter)
	if err != nil { t.Fatal(err) }
	fullColumns := full.Columns()
	for _, name := range []string{"id", "leftValue", "rightId", "rightValue"} {
		index := tableColumnIndex(fullColumns, name)
		if index < 0 || fullColumns[index].Type == nil || fullColumns[index].Type.Kind != semantic.TypeNullable {
			t.Fatalf("full outer column %q is not nullable: %#v", name, fullColumns)
		}
	}
}

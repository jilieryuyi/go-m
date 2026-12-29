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
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable(
		[]TableColumn{{Name: "rightId", TypeName: "number", Type: &number}, {Name: "rightValue", TypeName: "number", Type: &number, Optional: true}},
		[]Value{mustRecord(t, RecordField{Name: "rightId", Value: NumberFromInt64(1)}, RecordField{Name: "rightValue", Value: NumberFromInt64(100)})},
	)
	if err != nil {
		t.Fatal(err)
	}

	joined, err := left.JoinLazy(right, []string{"id"}, []string{"rightId"}, JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	columns := joined.Columns()
	for _, name := range []string{"rightId", "rightValue"} {
		index := tableColumnIndex(columns, name)
		if index < 0 || columns[index].Type == nil || columns[index].Type.String() != "number?" || columns[index].TypeName != "number?" {
			t.Fatalf("left outer column %q metadata = %#v", name, columns[index])
		}
		if columns[index].Optional {
			t.Fatalf("left outer column %q remains Optional although join materializes null for the absent side", name)
		}
	}
	if right.Columns()[1].Optional != true {
		t.Fatal("JoinLazy mutated the source table's Optional metadata")
	}
	materialized, err := joined.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := materialized.rows[1].FieldWithContext("rightValue", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("unmatched right value = %v, found=%v, err=%v", value, found, err)
	}

	full, err := left.JoinLazy(right, []string{"id"}, []string{"rightId"}, JoinKindFullOuter)
	if err != nil {
		t.Fatal(err)
	}
	fullColumns := full.Columns()
	for _, name := range []string{"id", "leftValue", "rightId", "rightValue"} {
		index := tableColumnIndex(fullColumns, name)
		if index < 0 || fullColumns[index].Type == nil || fullColumns[index].Type.Kind != semantic.TypeNullable {
			t.Fatalf("full outer column %q is not nullable: %#v", name, fullColumns)
		}
	}
}

func TestNestedJoinPropagatesNestedTableRowSchema(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	left, err := NewTable(
		[]TableColumn{{Name: "id", TypeName: "number", Type: &number}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable(
		[]TableColumn{
			{Name: "key", TypeName: "number", Type: &number},
			{Name: "description", TypeName: "text", Type: &textType, Optional: true},
		},
		[]Value{mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "description", Value: TextValue("one")})},
	)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.NestedJoin(NewEvaluationContext(), right, []string{"id"}, []string{"key"}, "details", JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	columns := joined.Columns()
	index := tableColumnIndex(columns, "details")
	if index < 0 {
		t.Fatal("missing nested output column")
	}
	column := columns[index]
	if column.Type == nil {
		t.Fatal("NestedJoin must expose structural nested table type")
	}
	want := "table<record{key: number, optional description: text}>"
	if column.Type.String() != want || column.TypeName != want {
		t.Fatalf("nested schema = Type:%v TypeName:%q, want %q", column.Type, column.TypeName, want)
	}
}

func TestNullableJoinColumnsPreservesLegacyTypeNames(t *testing.T) {
	columns := []TableColumn{
		{Name: "legacy", TypeName: "number"},
		{Name: "alreadyNullable", TypeName: "text?"},
		{Name: "unknown"},
		{Name: "structural", TypeName: "stale", Type: &semantic.Type{Kind: semantic.TypeNullable, Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "logical"}}},
	}
	got := nullableJoinColumns(columns)
	if got[0].Type != nil || got[0].TypeName != "number?" {
		t.Fatalf("legacy nullable metadata = %#v", got[0])
	}
	if got[1].TypeName != "text?" {
		t.Fatalf("already nullable legacy metadata = %#v", got[1])
	}
	if got[2].TypeName != "" || got[2].Type != nil {
		t.Fatalf("unknown metadata should remain unknown: %#v", got[2])
	}
	if got[3].Type == nil || got[3].Type.String() != "logical?" || got[3].TypeName != "logical?" {
		t.Fatalf("structural nullable metadata = %#v", got[3])
	}
	if columns[0].TypeName != "number" || columns[3].TypeName != "stale" {
		t.Fatalf("input columns were mutated: %#v", columns)
	}
}

func TestJoinOuterSchemaMarksLegacyTypeNameNullable(t *testing.T) {
	left, err := NewTable(
		[]TableColumn{{Name: "id", TypeName: "number"}},
		[]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})},
	)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable(
		[]TableColumn{{Name: "rightId", TypeName: "number"}, {Name: "payload", TypeName: "text"}},
		[]Value{mustRecord(t, RecordField{Name: "rightId", Value: NumberFromInt64(1)}, RecordField{Name: "payload", Value: TextValue("x")})},
	)
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"rightId"}, JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rightId", "payload"} {
		index := tableColumnIndex(joined.Columns(), name)
		if index < 0 || joined.Columns()[index].TypeName == "" || joined.Columns()[index].TypeName[len(joined.Columns()[index].TypeName)-1] != '?' {
			t.Fatalf("legacy join column %q schema = %#v", name, joined.Columns())
		}
	}
}

func TestNestedJoinMarksSynthesizedLeftColumnsNullable(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number, Optional: true},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: "number", Type: &number},
	}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, kind := range []JoinKind{JoinKindRightOuter, JoinKindFullOuter, JoinKindRightAnti} {
		t.Run(joinKindName(kind), func(t *testing.T) {
			joined, joinErr := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}
			columns := joined.Columns()
			index := tableColumnIndex(columns, "id")
			if index < 0 || columns[index].Type == nil ||
				columns[index].Type.String() != "number?" || columns[index].TypeName != "number?" {
				t.Fatalf("synthesized left key schema = %#v", columns)
			}
			if columns[index].Optional {
				t.Fatalf("synthesized left key must be Required + Nullable: %#v", columns[index])
			}
			wantRows := 1
			if kind == JoinKindFullOuter {
				wantRows = 2 // one unmatched left row and one unmatched right row
			}
			if joined.RowCount() != wantRows {
				t.Fatalf("rows = %d, want %d", joined.RowCount(), wantRows)
			}
			// Full outer output preserves unmatched left rows before appending
			// right-only rows. Locate the synthesized row by its NULL left key
			// rather than assuming it is always the first output row.
			rightOnlyRows := 0
			for rowIndex, row := range joined.rows {
				value, found, fieldErr := row.FieldWithContext("id", NewEvaluationContext())
				if fieldErr != nil {
					t.Fatalf("row %d left key: %v", rowIndex, fieldErr)
				}
				if !found {
					t.Fatalf("row %d is missing required left key", rowIndex)
				}
				if value.Kind() == KindNull {
					rightOnlyRows++
				}
			}
			if rightOnlyRows != 1 {
				t.Fatalf("right-only rows = %d, want 1", rightOnlyRows)
			}
		})
	}
}

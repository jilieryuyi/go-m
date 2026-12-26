package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestNestedJoinExpandPreservesNullableAndOptionalSchemaAcrossJoinKinds(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.NullableType(number)
	nullableText := semantic.NullableType(textType)

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "leftPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "leftPayload", Value: TextValue("left")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "rightPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(2)},
			RecordField{Name: "rightPayload", Value: TextValue("right")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		kind JoinKind
		leftSynthesized bool
		wantOuterRows int
		wantRows int
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter, wantOuterRows: 1},
		{name: "right outer", kind: JoinKindRightOuter, leftSynthesized: true, wantOuterRows: 1, wantRows: 1},
		{name: "full outer", kind: JoinKindFullOuter, leftSynthesized: true, wantOuterRows: 2, wantRows: 1},
		{name: "left anti", kind: JoinKindLeftAnti, wantOuterRows: 1},
		{name: "right anti", kind: JoinKindRightAnti, leftSynthesized: true, wantOuterRows: 1, wantRows: 1},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			joined, joinErr := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", test.kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}
			// NestedJoin is eager; assert its right-only row before expansion
			// so a failure can be attributed to NestedJoin or Expand precisely.
			if joined.RowCount() != test.wantOuterRows {
				t.Fatalf("nested join outer row count = %d, want %d", joined.RowCount(), test.wantOuterRows)
			}
			if test.wantRows > 0 {
				// Right-only rows are appended after left-side rows. For FullOuter,
				// the first outer row is the unmatched left row with an empty
				// nested table; inspect the final row that carries the right tail.
				rightOnlyRow := joined.rows[joined.RowCount()-1]
				nestedValue, found, fieldErr := rightOnlyRow.FieldWithContext("matches", NewEvaluationContext())
				if fieldErr != nil { t.Fatalf("read nested join payload: %v", fieldErr) }
				if !found { t.Fatal("nested join output is missing matches field") }
				nestedTable, ok := nestedValue.Table()
				if !ok { t.Fatalf("matches has kind %v, want table", nestedValue.Kind()) }
				if nestedTable == nil { t.Fatal("matches contains nil table") }
				if nestedTable.RowCount() != 1 {
					t.Fatalf("right-only nested table row count = %d, want 1", nestedTable.RowCount())
				}
			}
			expanded, expandErr := joined.ExpandTableColumn(NewEvaluationContext(),
				"matches", []string{"rightPayload"}, []string{"rightPayload"})
			if expandErr != nil {
				t.Fatal(expandErr)
			}
			columns := expanded.Columns()
			if len(columns) != 3 {
				t.Fatalf("expanded schema has %d columns: %#v", len(columns), columns)
			}
			if columns[0].Name != "id" || columns[1].Name != "leftPayload" || columns[2].Name != "rightPayload" {
				t.Fatalf("expanded column order = %#v", columns)
			}
			for i, column := range columns[:2] {
				wantType := nullableNumber.String()
				if i == 1 {
					wantType = nullableText.String()
				}
				if column.Type == nil || column.Type.String() != wantType {
					t.Fatalf("left payload type = %#v", column.Type)
				}
				if column.Optional == test.leftSynthesized {
					t.Fatalf("left column %q Optional=%v, want %v", column.Name, column.Optional, !test.leftSynthesized)
				}
			}
			rightColumn := columns[2]
			if rightColumn.Type == nil || rightColumn.Type.String() != nullableText.String() || !rightColumn.Optional {
				t.Fatalf("expanded right payload metadata = %#v; want nullable text + optional", rightColumn)
			}
			if expanded.RowCount() != test.wantRows {
				t.Fatalf("expanded row count = %d, want %d", expanded.RowCount(), test.wantRows)
			}
		})
	}
}

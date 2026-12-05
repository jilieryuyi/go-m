package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestJoinLazyPreservesDeclaredSchemaForZeroRowInputs(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableText := semantic.NullableType(textType)

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: number.String(), Type: &number},
		{Name: "leftOptional", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: number.String(), Type: &number},
		{Name: "rightNullable", TypeName: nullableText.String(), Type: &nullableText},
		{Name: "rightOptional", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		wantNames []string
		leftNullable, rightNullable bool
	}{
		{"inner", JoinKindInner, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, false, false},
		{"left outer", JoinKindLeftOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, false, true},
		{"right outer", JoinKindRightOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, true, false},
		{"full outer", JoinKindFullOuter, []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"}, true, true},
		{"left anti", JoinKindLeftAnti, []string{"id", "leftOptional"}, false, false},
		{"right anti", JoinKindRightAnti, []string{"key", "rightNullable", "rightOptional"}, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			columns := joined.Columns()
			if len(columns) != len(tc.wantNames) { t.Fatalf("schema columns = %#v; want %v", columns, tc.wantNames) }
			for i, name := range tc.wantNames {
				if columns[i].Name != name { t.Fatalf("column[%d] = %q; want %q", i, columns[i].Name, name) }
			}

			for _, name := range []string{"id", "leftOptional", "key", "rightNullable", "rightOptional"} {
				index := tableColumnIndex(columns, name)
				if index < 0 { continue }
				column := columns[index]
				wantNullable := (name == "id" || name == "leftOptional") && tc.leftNullable ||
					(name == "key" || name == "rightNullable" || name == "rightOptional") && tc.rightNullable
				if column.Type == nil { t.Fatalf("%s lost structural type", name) }
				if got := column.Type.Kind == semantic.TypeNullable; got != wantNullable {
					t.Fatalf("%s nullable=%v; want %v (type %s)", name, got, wantNullable, column.Type.String())
				}
				if (tc.leftNullable && (name == "id" || name == "leftOptional")) ||
					(tc.rightNullable && (name == "key" || name == "rightNullable" || name == "rightOptional")) {
					if column.Optional { t.Fatalf("%s must be required after outer-side null synthesis", name) }
				} else if name == "leftOptional" || name == "rightOptional" {
					if !column.Optional { t.Fatalf("%s must retain input Optional metadata", name) }
				}
			}

			materialized, materializeErr := joined.Materialize(NewEvaluationContext(), 0)
			if materializeErr != nil { t.Fatalf("materialize zero-row join: %v", materializeErr) }
			if materialized.RowCount() != 0 { t.Fatalf("rows=%d; want zero", materialized.RowCount()) }
			if len(materialized.Columns()) != len(columns) { t.Fatalf("materialized schema changed: %#v", materialized.Columns()) }
			for i := range columns {
				if materialized.Columns()[i].Name != columns[i].Name ||
					materialized.Columns()[i].TypeName != columns[i].TypeName ||
					materialized.Columns()[i].Optional != columns[i].Optional {
					t.Fatalf("materialization changed column %d: before=%#v after=%#v", i, columns[i], materialized.Columns()[i])
				}
			}
		})
	}

	if !left.Columns()[1].Optional || !right.Columns()[2].Optional {
		t.Fatal("JoinLazy mutated source Optional metadata")
	}
}

// P7-924: an empty side must not erase the populated side's rows or the
// declared schema; outer joins synthesize NULLs only for the absent side.
func TestJoinLazyPreservesSchemaAndRowsWhenExactlyOneInputIsEmpty(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	leftColumns := []TableColumn{
		{Name: "leftID", TypeName: number.String(), Type: &number},
		{Name: "leftValue", TypeName: textType.String(), Type: &textType},
	}
	rightColumns := []TableColumn{
		{Name: "rightID", TypeName: number.String(), Type: &number},
		{Name: "rightValue", TypeName: textType.String(), Type: &textType},
	}
	emptyLeft, err := NewTable(leftColumns, nil)
	if err != nil { t.Fatal(err) }
	emptyRight, err := NewTable(rightColumns, nil)
	if err != nil { t.Fatal(err) }
	leftPopulated, err := NewTable(leftColumns, []Value{
		mustRecord(t,
			RecordField{Name: "leftID", Value: NumberFromInt64(7)},
			RecordField{Name: "leftValue", Value: TextValue("left-row")},
		),
	})
	if err != nil { t.Fatal(err) }
	rightPopulated, err := NewTable(rightColumns, []Value{
		mustRecord(t,
			RecordField{Name: "rightID", Value: NumberFromInt64(9)},
			RecordField{Name: "rightValue", Value: TextValue("right-row")},
		),
	})
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		leftEmpty, rightEmpty bool
		wantRows int
		wantLeftNull, wantRightNull bool
	}{
		{"empty left inner", JoinKindInner, true, false, 0, false, false},
		{"empty left left outer", JoinKindLeftOuter, true, false, 0, false, false},
		{"empty left right outer", JoinKindRightOuter, true, false, 1, true, false},
		{"empty left full outer", JoinKindFullOuter, true, false, 1, true, false},
		{"empty left left anti", JoinKindLeftAnti, true, false, 0, false, false},
		{"empty left right anti", JoinKindRightAnti, true, false, 1, false, false},
		{"empty right inner", JoinKindInner, false, true, 0, false, false},
		{"empty right left outer", JoinKindLeftOuter, false, true, 1, false, true},
		{"empty right right outer", JoinKindRightOuter, false, true, 0, false, false},
		{"empty right full outer", JoinKindFullOuter, false, true, 1, false, true},
		{"empty right left anti", JoinKindLeftAnti, false, true, 1, false, false},
		{"empty right right anti", JoinKindRightAnti, false, true, 0, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			left, right := leftPopulated, rightPopulated
			if tc.leftEmpty { left = emptyLeft }
			if tc.rightEmpty { right = emptyRight }
			joined, joinErr := left.JoinLazy(right, []string{"leftID"}, []string{"rightID"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			materialized, materializeErr := joined.Materialize(NewEvaluationContext(), 0)
			if materializeErr != nil { t.Fatal(materializeErr) }
			if materialized.RowCount() != tc.wantRows {
				t.Fatalf("rows=%d; want %d", materialized.RowCount(), tc.wantRows)
			}
			if tc.kind == JoinKindLeftAnti {
				if len(materialized.Columns()) != len(leftColumns) { t.Fatalf("left anti schema=%#v", materialized.Columns()) }
			} else if tc.kind == JoinKindRightAnti {
				if len(materialized.Columns()) != len(rightColumns) { t.Fatalf("right anti schema=%#v", materialized.Columns()) }
			} else if len(materialized.Columns()) != len(leftColumns)+len(rightColumns) {
				t.Fatalf("joined schema=%#v", materialized.Columns())
			}
			if tc.wantRows == 0 { return }
			row := materialized.rows[0]
			if tc.kind != JoinKindRightAnti {
				value, found := row.Field("leftID")
				if !found { t.Fatal("missing leftID") }
				if tc.wantLeftNull && value.Kind() != KindNull { t.Fatalf("leftID=%s; want NULL", value) }
				if !tc.wantLeftNull && value.Kind() == KindNull { t.Fatal("leftID unexpectedly NULL") }
			}
			if tc.kind != JoinKindLeftAnti {
				value, found := row.Field("rightID")
				if !found { t.Fatal("missing rightID") }
				if tc.wantRightNull && value.Kind() != KindNull { t.Fatalf("rightID=%s; want NULL", value) }
				if !tc.wantRightNull && value.Kind() == KindNull { t.Fatal("rightID unexpectedly NULL") }
			}
		})
	}
}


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

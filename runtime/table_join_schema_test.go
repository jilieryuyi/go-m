package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTypedJoinSchemaNullabilityAndAntiProjection(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	left, err := NewTable([]TableColumn{
		{Name: "id", Type: &numberType},
		{Name: "leftValue", Type: &numberType},
	}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "leftValue", Value: NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "leftValue", Value: NumberFromInt64(20)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{
		{Name: "key", Type: &numberType},
		{Name: "rightValue", Type: &numberType},
	}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}, RecordField{Name: "rightValue", Value: NumberFromInt64(100)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(3)}, RecordField{Name: "rightValue", Value: NumberFromInt64(300)}),
	})
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		wantNames []string
		leftNullable, rightNullable bool
	}{
		{name: "inner", kind: JoinKindInner, wantNames: []string{"id", "leftValue", "key", "rightValue"}},
		{name: "left", kind: JoinKindLeftOuter, wantNames: []string{"id", "leftValue", "key", "rightValue"}, rightNullable: true},
		{name: "right", kind: JoinKindRightOuter, wantNames: []string{"id", "leftValue", "key", "rightValue"}, leftNullable: true},
		{name: "full", kind: JoinKindFullOuter, wantNames: []string{"id", "leftValue", "key", "rightValue"}, leftNullable: true, rightNullable: true},
		{name: "left anti", kind: JoinKindLeftAnti, wantNames: []string{"id", "leftValue"}},
		{name: "right anti", kind: JoinKindRightAnti, wantNames: []string{"key", "rightValue"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if joinErr != nil { t.Fatal(joinErr) }
			columns := joined.Columns()
			if len(columns) != len(tc.wantNames) {
				t.Fatalf("schema has %d columns (%#v), want %d: %v", len(columns), columns, len(tc.wantNames), tc.wantNames)
			}
			for i, name := range tc.wantNames {
				if columns[i].Name != name { t.Fatalf("column[%d]=%q, want %q", i, columns[i].Name, name) }
			}
			for _, name := range []string{"id", "leftValue", "key", "rightValue"} {
				index := tableColumnIndex(columns, name)
				if index < 0 { continue }
				columnType := columns[index].Type
				if columnType == nil { t.Fatalf("column %q lost structural type", name) }
				wantNullable := (name == "id" || name == "leftValue") && tc.leftNullable ||
					(name == "key" || name == "rightValue") && tc.rightNullable
				if got := columnType.Kind == semantic.TypeNullable; got != wantNullable {
					t.Fatalf("column %q nullable=%v, want %v (type=%s)", name, got, wantNullable, columnType.String())
				}
			}
			if _, materializeErr := joined.Materialize(NewEvaluationContext(), 0); materializeErr != nil {
				t.Fatalf("materialize: %v", materializeErr)
			}
		})
	}
}

package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTypedOuterJoinWidensNullableSide(t *testing.T) {
	numberType := semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}
	left, err := NewTable([]TableColumn{{Name:"id", Type:&numberType}, {Name:"leftValue", Type:&numberType}}, []Value{
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(1)}, RecordField{Name:"leftValue", Value:NumberFromInt64(10)}),
		mustRecord(t, RecordField{Name:"id", Value:NumberFromInt64(2)}, RecordField{Name:"leftValue", Value:NumberFromInt64(20)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name:"key", Type:&numberType}, {Name:"rightValue", Type:&numberType}}, []Value{
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(1)}, RecordField{Name:"rightValue", Value:NumberFromInt64(100)}),
		mustRecord(t, RecordField{Name:"key", Value:NumberFromInt64(3)}, RecordField{Name:"rightValue", Value:NumberFromInt64(300)}),
	})
	if err != nil { t.Fatal(err) }

	cases := []struct {
		name string
		kind JoinKind
		leftNullable, rightNullable bool
	}{
		{name:"inner", kind:JoinKindInner},
		{name:"left", kind:JoinKindLeftOuter, rightNullable:true},
		{name:"right", kind:JoinKindRightOuter, leftNullable:true},
		{name:"full", kind:JoinKindFullOuter, leftNullable:true, rightNullable:true},
		{name:"left anti", kind:JoinKindLeftAnti, rightNullable:true},
		{name:"right anti", kind:JoinKindRightAnti, leftNullable:true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, tc.kind)
			if err != nil { t.Fatal(err) }
			columns := joined.Columns()
			leftType := columns[0].Type
			rightType := columns[2].Type
			if got := leftType.Kind == semantic.TypeNullable; got != tc.leftNullable {
				t.Fatalf("left nullable = %v, want %v (type=%v)", got, tc.leftNullable, leftType)
			}
			if got := rightType.Kind == semantic.TypeNullable; got != tc.rightNullable {
				t.Fatalf("right nullable = %v, want %v (type=%v)", got, tc.rightNullable, rightType)
			}
			if _, err := joined.Materialize(NewEvaluationContext(), 0); err != nil { t.Fatalf("materialize: %v", err) }
		})
	}
}

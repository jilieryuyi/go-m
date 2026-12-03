package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestNestedJoinPreservesNestedRowSchemaForZeroRowInputs(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &numberType}

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: numberType.String(), Type: &numberType},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: numberType.String(), Type: &numberType},
		{Name: "requiredNullable", TypeName: nullableNumber.String(), Type: &nullableNumber},
		{Name: "optionalText", TypeName: textType.String(), Type: &textType, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	kinds := []struct {
		name string
		kind JoinKind
		leftNullable bool
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter},
		{name: "right outer", kind: JoinKindRightOuter, leftNullable: true},
		{name: "full outer", kind: JoinKindFullOuter, leftNullable: true},
		{name: "left anti", kind: JoinKindLeftAnti},
		{name: "right anti", kind: JoinKindRightAnti, leftNullable: true},
	}

	for _, tc := range kinds {
		t.Run(tc.name, func(t *testing.T) {
			joined, err := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			if joined.RowCount() != 0 {
				t.Fatalf("zero-row inputs produced %d rows", joined.RowCount())
			}

			columns := joined.Columns()
			if len(columns) != 2 || columns[1].Name != "matches" {
				t.Fatalf("output columns = %#v; want id, matches", columns)
			}
			if got := columns[0].Type.Kind == semantic.TypeNullable; got != tc.leftNullable {
				t.Fatalf("left key nullable = %v; want %v", got, tc.leftNullable)
			}
			if columns[0].Optional {
				t.Fatal("synthesized left key must be Required, not Optional")
			}

			nestedType := columns[1].Type
			if nestedType == nil || nestedType.Kind != semantic.TypeTable || nestedType.Row == nil {
				t.Fatalf("nested column type = %#v; want table row type", nestedType)
			}
			fields := nestedType.Row.Fields
			if len(fields) != 3 {
				t.Fatalf("nested row fields = %#v; want 3 fields", fields)
			}
			if fields[0].Name != "key" || fields[1].Name != "requiredNullable" || fields[2].Name != "optionalText" {
				t.Fatalf("nested field order = %#v", fields)
			}
			if fields[1].Type.String() != nullableNumber.String() || fields[1].Optional {
				t.Fatalf("required nullable field metadata = %#v", fields[1])
			}
			if fields[2].Type.String() != textType.String() || !fields[2].Optional {
				t.Fatalf("optional text field metadata = %#v", fields[2])
			}
			if columns[1].TypeName != nestedType.String() {
				t.Fatalf("legacy nested TypeName = %q; want %q", columns[1].TypeName, nestedType.String())
			}
		})
	}
}

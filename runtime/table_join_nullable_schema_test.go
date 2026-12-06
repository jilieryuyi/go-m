package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestJoinOuterNullabilityIsIdempotentForAlreadyNullableColumns(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.NullableType(number)

	left, err := NewTable([]TableColumn{
		{Name: "leftKey", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "leftPayload", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "rightKey", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "rightPayload", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		kind JoinKind
		leftSynthesized bool
		rightSynthesized bool
		antiSide string
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter, rightSynthesized: true},
		{name: "right outer", kind: JoinKindRightOuter, leftSynthesized: true},
		{name: "full outer", kind: JoinKindFullOuter, leftSynthesized: true, rightSynthesized: true},
		{name: "left anti", kind: JoinKindLeftAnti, antiSide: "left"},
		{name: "right anti", kind: JoinKindRightAnti, antiSide: "right"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.JoinLazy(right, []string{"leftKey"}, []string{"rightKey"}, tc.kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}

			wantNames := []string{"leftKey", "leftPayload", "rightKey", "rightPayload"}
			if tc.antiSide == "left" {
				wantNames = []string{"leftKey", "leftPayload"}
			} else if tc.antiSide == "right" {
				wantNames = []string{"rightKey", "rightPayload"}
			}
			columns := joined.Columns()
			if len(columns) != len(wantNames) {
				t.Fatalf("column count = %d; want %d: %#v", len(columns), len(wantNames), columns)
			}

			for i, name := range wantNames {
				column := columns[i]
				if column.Name != name {
					t.Fatalf("column[%d] = %q; want %q", i, column.Name, name)
				}
				if column.Type == nil || column.Type.String() != nullableNumber.String() {
					t.Fatalf("%s type = %#v; want %s", name, column.Type, nullableNumber.String())
				}
				synthesized := (name == "leftKey" || name == "leftPayload") && tc.leftSynthesized ||
					(name == "rightKey" || name == "rightPayload") && tc.rightSynthesized
				if column.Optional != !synthesized {
					t.Fatalf("%s Optional = %v; want %v", name, column.Optional, !synthesized)
				}
				if column.TypeName != nullableNumber.String() {
					t.Fatalf("%s TypeName = %q; want %q", name, column.TypeName, nullableNumber.String())
				}
			}
		})
	}

	if !left.Columns()[0].Optional || !right.Columns()[0].Optional {
		t.Fatal("JOIN mutated source Optional metadata")
	}
}

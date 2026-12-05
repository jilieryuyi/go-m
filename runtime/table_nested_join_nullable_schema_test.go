package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestNestedJoinPreservesAlreadyNullableInputSchemaAcrossJoinKinds(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.NullableType(number)
	nullableText := semantic.NullableType(textType)

	left, err := NewTable([]TableColumn{
		{Name: "id", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "leftPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewTable([]TableColumn{
		{Name: "key", TypeName: nullableNumber.String(), Type: &nullableNumber, Optional: true},
		{Name: "rightPayload", TypeName: nullableText.String(), Type: &nullableText, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		kind JoinKind
		leftSynthesized bool
	}{
		{name: "inner", kind: JoinKindInner},
		{name: "left outer", kind: JoinKindLeftOuter},
		{name: "right outer", kind: JoinKindRightOuter, leftSynthesized: true},
		{name: "full outer", kind: JoinKindFullOuter, leftSynthesized: true},
		{name: "left anti", kind: JoinKindLeftAnti},
		{name: "right anti", kind: JoinKindRightAnti, leftSynthesized: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			joined, joinErr := left.NestedJoin(NewEvaluationContext(), right,
				[]string{"id"}, []string{"key"}, "matches", tc.kind)
			if joinErr != nil {
				t.Fatal(joinErr)
			}
			columns := joined.Columns()
			if len(columns) != 3 {
				t.Fatalf("output schema has %d columns; want left fields plus nested table: %#v", len(columns), columns)
			}

			for i, name := range []string{"id", "leftPayload"} {
				column := columns[i]
				if column.Name != name {
					t.Fatalf("left column[%d] = %q; want %q", i, column.Name, name)
				}
				wantType := nullableNumber.String()
				if i == 1 {
					wantType = nullableText.String()
				}
				if column.Type == nil || column.Type.String() != wantType {
					t.Fatalf("%s type = %#v; want %s", name, column.Type, wantType)
				}
				if column.TypeName != column.Type.String() {
					t.Fatalf("%s TypeName = %q; want %q", name, column.TypeName, column.Type.String())
				}
				if column.Optional == tc.leftSynthesized {
					t.Fatalf("%s Optional = %v; want %v", name, column.Optional, !tc.leftSynthesized)
				}
			}

			nested := columns[2]
			if nested.Name != "matches" || nested.Type == nil ||
				nested.Type.Kind != semantic.TypeTable || nested.Type.Row == nil {
				t.Fatalf("nested output column = %#v; want table with row schema", nested)
			}
			if nested.TypeName != nested.Type.String() {
				t.Fatalf("nested TypeName = %q; want %q", nested.TypeName, nested.Type.String())
			}
			fields := nested.Type.Row.Fields
			if len(fields) != 2 || fields[0].Name != "key" || fields[1].Name != "rightPayload" {
				t.Fatalf("nested row fields = %#v; want key, rightPayload", fields)
			}
			if fields[0].Type == nil || fields[0].Type.String() != nullableNumber.String() || !fields[0].Optional {
				t.Fatalf("nested key metadata = %#v; want nullable + optional", fields[0])
			}
			if fields[1].Type == nil || fields[1].Type.String() != nullableText.String() || !fields[1].Optional {
				t.Fatalf("nested payload metadata = %#v; want nullable + optional", fields[1])
			}
		})
	}

	if !left.Columns()[0].Optional || !left.Columns()[1].Optional ||
		!right.Columns()[0].Optional || !right.Columns()[1].Optional {
		t.Fatal("NestedJoin mutated source Optional metadata")
	}
}

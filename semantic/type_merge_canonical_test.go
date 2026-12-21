package semantic

import (
	"reflect"
	"testing"
)

func TestMergeTypesCanonicalizesRecordFieldsAcrossOperandOrder(t *testing.T) {
	number := primitive("number")
	textType := primitive("text")
	left := Type{Kind: TypeRecord, Open: true, Fields: []TypeField{
		{Name: "zeta", Type: Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "z", Type: number},
			{Name: "a", Type: textType},
		}}},
		{Name: "alpha", Type: number},
	}}
	right := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "middle", Type: primitive("logical")},
		{Name: "zeta", Type: Type{Kind: TypeRecord, Fields: []TypeField{
			{Name: "b", Type: textType},
			{Name: "a", Type: number},
		}}},
	}}

	forward := MergeTypes(left, right)
	reverse := MergeTypes(right, left)
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatalf("record merge depends on operand order:\nforward: %#v\nreverse: %#v", forward, reverse)
	}
	want := []string{"alpha", "middle", "zeta"}
	got := make([]string, len(forward.Fields))
	for i, field := range forward.Fields {
		got[i] = field.Name
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("outer field order = %v, want %v", got, want)
	}
	nested := forward.Fields[2].Type
	nestedNames := make([]string, len(nested.Fields))
	for i, field := range nested.Fields {
		nestedNames[i] = field.Name
	}
	if !reflect.DeepEqual(nestedNames, []string{"a", "b", "z"}) {
		t.Fatalf("nested field order = %v, want [a b z]", nestedNames)
	}
}

func TestMergeTypesCanonicalizesTableRowFields(t *testing.T) {
	leftRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "z", Type: primitive("number")},
		{Name: "a", Type: primitive("text")},
	}}
	rightRow := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "m", Type: primitive("logical")},
		{Name: "a", Type: primitive("text")},
	}}
	left := Type{Kind: TypeTable, Row: typePointer(leftRow)}
	right := Type{Kind: TypeTable, Row: typePointer(rightRow)}

	forward := MergeTypes(left, right)
	reverse := MergeTypes(right, left)
	if !reflect.DeepEqual(forward, reverse) {
		t.Fatalf("table merge depends on operand order:\nforward: %s\nreverse: %s", forward.String(), reverse.String())
	}
	if forward.Row == nil || len(forward.Row.Fields) != 3 {
		t.Fatalf("merged table row = %s, want three fields", forward.String())
	}
	for i, want := range []string{"a", "m", "z"} {
		if got := forward.Row.Fields[i].Name; got != want {
			t.Fatalf("row field[%d] = %q, want %q", i, got, want)
		}
	}
}

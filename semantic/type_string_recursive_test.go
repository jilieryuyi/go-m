package semantic

import (
	"strings"
	"testing"
)

func TestTypeStringRendersRecursiveList(t *testing.T) {
	typ := Type{Kind: TypeList}
	typ.Item = &typ
	if got, want := typ.String(), "list<list<<recursive>>>"; got != want {
		t.Fatalf("recursive list String() = %q, want %q", got, want)
	}
}

func TestTypeStringRendersRecursiveRecordAndTable(t *testing.T) {
	record := Type{Kind: TypeRecord, Open: true}
	record.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeTable, Row: &record}},
		{Name: "value", Type: primitive("number")},
	}
	got := record.String()
	if !strings.Contains(got, "next: table<<recursive>>") || !strings.Contains(got, "value: number") {
		t.Fatalf("recursive record String() = %q", got)
	}
}

func TestTypeStringRendersRecursiveFunctionReturn(t *testing.T) {
	function := Type{Kind: TypeFunction}
	function.Return = &function
	if got, want := function.String(), "function() as function() as <recursive>"; got != want {
		t.Fatalf("recursive function String() = %q, want %q", got, want)
	}
}

func TestTypeStringExpandsSharedAcyclicSubgraphs(t *testing.T) {
	shared := Type{Kind: TypeList, Item: typePointer(primitive("text"))}
	typ := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: Type{Kind: TypeNullable, Item: &shared}},
		{Name: "right", Type: Type{Kind: TypeTable, Row: &shared}},
	}}
	if got, want := typ.String(), "record{left: list<text>?, right: table<list<text>>}"; got != want {
		t.Fatalf("shared acyclic graph String() = %q, want %q", got, want)
	}
}

func TestTypeStringPreservesNilPayloadFormatting(t *testing.T) {
	cases := []struct{ typ Type; want string }{
		{Type{Kind: TypeNullable}, "nullable<unknown>"},
		{Type{Kind: TypeList}, "list<unknown>"},
		{Type{Kind: TypeTable}, "table<unknown>"},
	}
	for _, test := range cases {
		if got := test.typ.String(); got != test.want {
			t.Errorf("String() = %q, want %q", got, test.want)
		}
	}
}

func TestTypeStringDoesNotDoubleWrapOptionalNullableParameters(t *testing.T) {
	typ := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "value", Optional: true, Type: NullableType(primitive("number"))},
	}}
	if got, want := typ.String(), "function(optional value: number?) as unknown"; got != want {
		t.Fatalf("optional nullable parameter String() = %q, want %q", got, want)
	}
}

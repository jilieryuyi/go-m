package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestMergeSemanticTypesAnyAbsorbsNullable(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	nullableAny := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.AnyType())}
	nullableUnknown := semantic.Type{Kind: semantic.TypeNullable, Item: typePointer(semantic.UnknownType())}
	cases := []struct {
		name string
		left semantic.Type
		right semantic.Type
	}{
		{name: "any with nullable", left: semantic.AnyType(), right: nullableNumber},
		{name: "nullable with any", left: nullableNumber, right: semantic.AnyType()},
		{name: "unknown with nullable", left: semantic.UnknownType(), right: nullableNumber},
		{name: "nullable with unknown", left: nullableNumber, right: semantic.UnknownType()},
		{name: "nullable any with concrete", left: nullableAny, right: number},
		{name: "nullable unknown with concrete", left: nullableUnknown, right: number},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeSemanticTypes(tc.left, tc.right)
			if got.Kind != semantic.TypeAny || got.String() != "any" {
				t.Fatalf("merged type = %#v (%s), want any", got, got.String())
			}
		})
	}
}

func TestMergeSemanticTypesPreservesRealNullability(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	cases := []struct {
		name string
		left semantic.Type
		right semantic.Type
		want string
	}{
		{name: "nullable and required", left: nullableNumber, right: number, want: "number?"},
		{name: "null and required", left: semantic.Type{Kind: semantic.TypeNull}, right: number, want: "number?"},
		{name: "same nullable", left: nullableNumber, right: nullableNumber, want: "number?"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeSemanticTypes(tc.left, tc.right)
			if got.String() != tc.want {
				t.Fatalf("merged type = %s, want %s", got.String(), tc.want)
			}
		})
	}
}

func TestMergeSemanticTypesRecursivelyMergesNestedRecordNullability(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	text := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	left := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "payload", Type: semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
			{Name: "value", Type: number},
			{Name: "label", Type: text},
		}}},
	}}
	right := semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
		{Name: "payload", Type: semantic.Type{Kind: semantic.TypeRecord, Fields: []semantic.TypeField{
			{Name: "value", Type: nullableNumber},
			{Name: "extra", Type: text},
		}}},
	}}
	got := mergeSemanticTypes(left, right)
	if got.Kind != semantic.TypeRecord || len(got.Fields) != 1 {
		t.Fatalf("merged root = %#v", got)
	}
	payload := got.Fields[0]
	if payload.Type.Kind != semantic.TypeRecord {
		t.Fatalf("payload type = %#v", payload.Type)
	}
	nested := make(map[string]semantic.TypeField)
	for _, field := range payload.Type.Fields {
		nested[field.Name] = field
	}
	if field := nested["value"]; field.Type.String() != "number?" {
		t.Fatalf("payload.value = %s, want number?", field.Type.String())
	}
	if field := nested["label"]; !field.Optional || field.Type.String() != "text" {
		t.Fatalf("payload.label = %#v, want Optional text", field)
	}
	if field := nested["extra"]; !field.Optional || field.Type.String() != "text" {
		t.Fatalf("payload.extra = %#v, want Optional text", field)
	}
}

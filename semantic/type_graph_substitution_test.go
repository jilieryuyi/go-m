package semantic

import (
	"strings"
	"testing"
)

func TestSubstituteTypeCheckedRejectsUnusedCyclicReplacement(t *testing.T) {
	cyclic := Type{Kind: TypeList}
	cyclic.Item = &cyclic
	source := primitive("number")

	_, err := SubstituteTypeChecked(source, map[string]Type{"Unused": cyclic})
	if err == nil {
		t.Fatal("checked substitution must validate every supplied replacement, even unused entries")
	}
	if !strings.Contains(err.Error(), "invalid replacement for Unused") {
		t.Fatalf("error = %v, want deterministic replacement name", err)
	}
}

func TestSubstituteTypeCheckedAcceptsSharedAcyclicReplacement(t *testing.T) {
	shared := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "value", Type: primitive("number")},
	}}
	source := Type{Kind: TypeRecord, Fields: []TypeField{
		{Name: "left", Type: genericTestVariable("T")},
		{Name: "right", Type: Type{Kind: TypeList, Item: typePointer(genericTestVariable("T"))}},
	}}
	got, err := SubstituteTypeChecked(source, map[string]Type{"T": shared})
	if err != nil {
		t.Fatalf("shared acyclic replacement rejected: %v", err)
	}
	if want := "record{left: record{value: number}, right: list<record{value: number}>}"; got.String() != want {
		t.Fatalf("checked substitution = %s, want %s", got.String(), want)
	}

	// The two occurrences must be independent copies even though the input
	// replacement was a shared value.
	got.Fields[0].Type.Fields[0].Name = "changed"
	if got.Fields[1].Type.Item.Fields[0].Name != "value" {
		t.Fatal("separate substitutions unexpectedly share mutable replacement storage")
	}
	if shared.Fields[0].Name != "value" {
		t.Fatal("checked substitution mutated caller-owned replacement")
	}
}

func TestSubstituteTypeCheckedReportsNestedReplacementPath(t *testing.T) {
	cyclic := Type{Kind: TypeTable}
	cyclic.Row = &cyclic
	source := Type{Kind: TypeFunction, Parameters: []FunctionTypeParameter{
		{Name: "input", Type: Type{Kind: TypeList, Item: typePointer(genericTestVariable("T"))}},
	}}

	_, err := SubstituteTypeChecked(source, map[string]Type{"T": cyclic})
	if err == nil {
		t.Fatal("expected recursive replacement error")
	}
	for _, fragment := range []string{"invalid replacement for T", "recursive semantic type", "type.row"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not contain %q", err, fragment)
		}
	}
}

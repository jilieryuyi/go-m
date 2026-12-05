package semantic

import (
	"errors"
	"testing"
)

func TestGenericUnificationRejectsRecursiveGraphsAtomically(t *testing.T) {
	pattern := Type{Kind: TypeList}
	actual := Type{Kind: TypeList}
	pattern.Item = &pattern
	actual.Item = &actual
	variables := map[string]Type{"Existing": primitive("number")}

	err := unifyTypeVariablesDetailed(pattern, actual, variables)
	var unificationError *GenericUnificationError
	if !errors.As(err, &unificationError) {
		t.Fatalf("unification error = %v, want *GenericUnificationError", err)
	}
	if unificationError.Stage != "recursive graph validation" {
		t.Fatalf("error stage = %q, want recursive graph validation", unificationError.Stage)
	}
	if len(variables) != 1 || variables["Existing"].String() != "number" {
		t.Fatalf("failed recursive unification mutated bindings: %#v", variables)
	}
}

func TestGenericTypeVariableNamesHandlesRecursiveGraphs(t *testing.T) {
	root := Type{Kind: TypeRecord}
	root.Fields = []TypeField{
		{Name: "self", Type: Type{Kind: TypeList, Item: &root}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	got := genericTypeVariableNames(root)
	if len(got) != 1 || got[0] != "T" {
		t.Fatalf("generic variables = %#v, want [T]", got)
	}
}

func TestGenericCallbackEvidenceNamesHandlesRecursiveGraphs(t *testing.T) {
	result := Type{Kind: TypeRecord}
	result.Fields = []TypeField{
		{Name: "self", Type: Type{Kind: TypeList, Item: &result}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "R"}},
	}
	callback := Type{Kind: TypeFunction, Return: &result}
	got := genericCallbackEvidenceVariableNames(callback)
	if len(got) != 1 || got[0] != "R" {
		t.Fatalf("callback evidence variables = %#v, want [R]", got)
	}
}

func TestGenericConstraintMismatchPathHandlesRecursiveGraphs(t *testing.T) {
	left := Type{Kind: TypeList}
	right := Type{Kind: TypeList}
	left.Item, right.Item = &left, &right
	if got := genericConstraintMismatchPath(left, right); got != "recursive" {
		t.Fatalf("mismatch path = %q, want recursive", got)
	}
}

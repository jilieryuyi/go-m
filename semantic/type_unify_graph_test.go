package semantic

import (
	"errors"
	"testing"
)

func recursiveGenericRecord(variable string, field Type) Type {
	root := Type{Kind: TypeRecord, Open: true}
	root.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &root}},
		{Name: "value", Type: field},
	}
	return root
}

func TestGenericUnificationSupportsRecursiveRecordGraphs(t *testing.T) {
	pattern := recursiveGenericRecord("T", Type{Kind: TypeVariable, Name: "T"})
	actual := recursiveGenericRecord("", primitive("number"))
	variables := make(map[string]Type)
	if err := unifyTypeVariablesDetailed(pattern, actual, variables); err != nil {
		t.Fatalf("unify recursive records: %v", err)
	}
	if got := variables["T"].String(); got != "number" {
		t.Fatalf("T = %s, want number", got)
	}
}

func TestGenericUnificationSupportsRecursiveListGraphs(t *testing.T) {
	pattern := Type{Kind: TypeList}
	actual := Type{Kind: TypeList}
	pattern.Item, actual.Item = &pattern, &actual
	if err := unifyTypeVariablesDetailed(pattern, actual, map[string]Type{}); err != nil {
		t.Fatalf("unify recursive lists: %v", err)
	}
}

func TestGenericUnificationRecursiveRecordOccursCheck(t *testing.T) {
	actual := Type{Kind: TypeRecord, Open: true}
	actual.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actual}},
		{Name: "value", Type: Type{Kind: TypeVariable, Name: "T"}},
	}
	variables := map[string]Type{"Existing": primitive("text")}
	err := unifyTypeVariablesDetailed(Type{Kind: TypeVariable, Name: "T"}, actual, variables)
	var unificationError *GenericUnificationError
	if !errors.As(err, &unificationError) {
		t.Fatalf("error = %v, want structured occurs-check failure", err)
	}
	if variables["Existing"].String() != "text" || len(variables) != 1 {
		t.Fatalf("failed recursive occurs check mutated bindings: %#v", variables)
	}
}

func TestGenericUnificationRecursiveMismatchIsAtomic(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Open: true}
	actual := Type{Kind: TypeRecord, Open: true}
	pattern.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &pattern}},
		{Name: "value", Type: primitive("number")},
	}
	actual.Fields = []TypeField{
		{Name: "next", Type: Type{Kind: TypeList, Item: &actual}},
		{Name: "value", Type: primitive("text")},
	}
	variables := map[string]Type{"Existing": primitive("logical")}
	err := unifyTypeVariablesDetailed(pattern, actual, variables)
	if err == nil { t.Fatal("expected incompatible recursive record field") }
	if variables["Existing"].String() != "logical" || len(variables) != 1 {
		t.Fatalf("failed recursive unification mutated bindings: %#v", variables)
	}
}

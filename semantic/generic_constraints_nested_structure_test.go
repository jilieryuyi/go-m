package semantic

import (
    "errors"
    "testing"
)

func TestCollectGenericBoundsThroughNestedRecordTableList(t *testing.T) {
    variable := Type{Kind: TypeVariable, Name: "T"}
    pattern := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(variable)}}}})}}}}
    actual := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(primitive("number"))}}}})}}}}
    constraints := NewGenericConstraintSet()
    if !collectGenericBoundsAtPolarity(pattern, actual, genericCovariant, constraints, "argument") {
        t.Fatal("nested structural constraint collection failed")
    }
    solved, err := constraints.Solve()
    if err != nil { t.Fatalf("Solve() error = %v", err) }
    if got, want := solved["T"].String(), "number"; got != want { t.Fatalf("T = %s, want %s", got, want) }
    if got, want := constraints.lowerSources["T"][solved["T"].String()], "argument.field.Payload.row.field.Items.item"; got != want {
        t.Fatalf("T provenance = %q, want %q", got, want)
    }
}

func TestNestedRecordTableListConflictReportsStructuralMismatch(t *testing.T) {
    variable := Type{Kind: TypeVariable, Name: "T"}
    pattern := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(variable)}}}})}}}}
    makeActual := func(item Type) Type {
        return Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: Type{Kind: TypeList, Item: typePointer(item)}}}})}}}}
    }
    constraints := NewGenericConstraintSet()
    for _, evidence := range []struct { typ Type; path string }{{primitive("number"), "first.argument"}, {primitive("text"), "second.argument"}} {
        if !collectGenericBoundsAtPolarity(pattern, makeActual(evidence.typ), genericCovariant, constraints, evidence.path) { t.Fatalf("failed to collect %s evidence", evidence.path) }
    }
    _, err := constraints.Solve()
    var conflict *GenericConstraintError
    if !errors.As(err, &conflict) { t.Fatalf("Solve() error = %v, want *GenericConstraintError", err) }
    if got, want := conflict.MismatchPath, "Payload.row.Items.item"; got != want { t.Fatalf("mismatch path = %q, want %q", got, want) }
    if conflict.FirstPath == "" || conflict.SecondPath == "" { t.Fatalf("conflict lost provenance: %#v", conflict) }
}

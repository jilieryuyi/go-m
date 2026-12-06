package semantic

import (
    "errors"
    "testing"
)

func nestedRecordTableListPattern() Type {
    variable := Type{Kind: TypeVariable, Name: "T"}
    items := Type{Kind: TypeList, Item: typePointer(variable)}
    row := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: items}}}
    payload := Type{Kind: TypeTable, Row: typePointer(row)}
    return Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: payload}}}
}

func nestedRecordTableListActual(item Type) Type {
    items := Type{Kind: TypeList, Item: typePointer(item)}
    row := Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Items", Type: items}}}
    payload := Type{Kind: TypeTable, Row: typePointer(row)}
    return Type{Kind: TypeRecord, Fields: []TypeField{{Name: "Payload", Type: payload}}}
}

func TestCollectGenericBoundsThroughNestedRecordTableList(t *testing.T) {
    constraints := NewGenericConstraintSet()
    if !collectGenericBoundsAtPolarity(nestedRecordTableListPattern(), nestedRecordTableListActual(primitive("number")), genericCovariant, constraints, "argument") {
        t.Fatal("nested structural constraint collection failed")
    }
    solved, err := constraints.Solve()
    if err != nil {
        t.Fatalf("Solve() error = %v", err)
    }
    if got, want := solved["T"].String(), "number"; got != want {
        t.Fatalf("T = %s, want %s", got, want)
    }
    if got, want := constraints.lowerSources["T"][solved["T"].String()], "argument.field.Payload.row.field.Items.item"; got != want {
        t.Fatalf("T provenance = %q, want %q", got, want)
    }
}

func TestNestedRecordTableListConflictReportsStructuralMismatch(t *testing.T) {
    constraints := NewGenericConstraintSet()
    for _, evidence := range []struct {
        typ  Type
        path string
    }{
        {typ: primitive("number"), path: "first.argument"},
        {typ: primitive("text"), path: "second.argument"},
    } {
        if !collectGenericBoundsAtPolarity(nestedRecordTableListPattern(), nestedRecordTableListActual(evidence.typ), genericCovariant, constraints, evidence.path) {
            t.Fatalf("failed to collect %s evidence", evidence.path)
        }
    }
    _, err := constraints.Solve()
    var conflict *GenericConstraintError
    if !errors.As(err, &conflict) {
        t.Fatalf("Solve() error = %v, want *GenericConstraintError", err)
    }
    if got, want := conflict.MismatchPath, "Payload.row.Items.item"; got != want {
        t.Fatalf("mismatch path = %q, want %q", got, want)
    }
    if conflict.FirstPath == "" || conflict.SecondPath == "" {
        t.Fatalf("conflict lost provenance: %#v", conflict)
    }
}


func TestStructuralDependentBoundRelationsRetainDeclarationLocation(t *testing.T) {
	pattern := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Payload",
		Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{
			Name: "Items",
			Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "U"})},
		}}})},
	}}}
	actual := Type{Kind: TypeRecord, Fields: []TypeField{{
		Name: "Payload",
		Type: Type{Kind: TypeTable, Row: typePointer(Type{Kind: TypeRecord, Fields: []TypeField{{
			Name: "Items",
			Type: Type{Kind: TypeList, Item: typePointer(Type{Kind: TypeVariable, Name: "V"})},
		}}})},
	}}}
	location := &SourceSpan{
		File: "signature.m", Start: 30, End: 48,
		StartLine: 3, StartColumn: 4, EndLine: 3, EndColumn: 22,
	}
	constraints := NewGenericConstraintSet()
	if !collectGenericBoundsAtPolarityWithRelationLocation(
		pattern, actual, genericCovariant, constraints,
		"declared.T.upper", location,
	) {
		t.Fatal("structural dependent-bound relation collection failed")
	}
	snapshot := constraints.GraphSnapshot()
	if len(snapshot.Edges) != 1 {
		t.Fatalf("relation edges = %d, want 1: %+v", len(snapshot.Edges), snapshot.Edges)
	}
	edge := snapshot.Edges[0]
	if edge.Sub != "V" || edge.Super != "U" || edge.ID == "" ||
		edge.Location == nil || *edge.Location != *location {
		t.Fatalf("structural relation lost declaration provenance: %+v", edge)
	}
	_, err := constraints.Solve()
	if err != nil {
		t.Fatalf("Solve() error = %v, want unconstrained relation to remain solvable", err)
	}
}

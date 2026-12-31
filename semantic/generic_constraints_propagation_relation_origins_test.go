package semantic

import (
	"errors"
	"testing"
)

func TestGenericConstraintEvidenceRetainsAllRelationOriginsOnPropagationEdges(t *testing.T) {
	constraints := NewGenericConstraintSet()
	ab1 := SourceSpan{File: "a.m", Start: 10, End: 11}
	ab2 := SourceSpan{File: "b.m", Start: 20, End: 21}
	bc := SourceSpan{File: "c.m", Start: 30, End: 31}
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "input.value"); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("A", "B", &ab1); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("A", "B", &ab2); err != nil { t.Fatal(err) }
	if err := constraints.AddSubtypeRelationAt("B", "C", &bc); err != nil { t.Fatal(err) }
	if err := constraints.AddUpperBoundAt("C", primitive("text"), "output.bound"); err != nil { t.Fatal(err) }

	_, err := constraints.Solve()
	var constraintErr *GenericConstraintError
	if !errors.As(err, &constraintErr) { t.Fatalf("error = %v, want *GenericConstraintError", err) }
	foundAB, foundBC := false, false
	for _, evidence := range constraintErr.Evidence {
		for _, edge := range evidence.PropagationEdges {
			if edge.RelationSub == "A" && edge.RelationSuper == "B" {
				foundAB = true
				if len(edge.RelationLocations) != 2 || len(edge.RelationOrigins) != 2 {
					t.Fatalf("A <: B edge provenance = %#v, want both declarations", edge)
				}
			}
			if edge.RelationSub == "B" && edge.RelationSuper == "C" {
				foundBC = true
				if len(edge.RelationLocations) != 1 || len(edge.RelationOrigins) != 1 {
					t.Fatalf("B <: C edge provenance = %#v, want one declaration", edge)
				}
			}
		}
	}
	if !foundAB || !foundBC { t.Fatalf("missing propagated relation evidence: A->B=%v B->C=%v; evidence=%#v", foundAB, foundBC, constraintErr.Evidence) }
}

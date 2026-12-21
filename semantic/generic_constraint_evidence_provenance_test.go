package semantic

import (
	"reflect"
	"testing"
)

func TestGenericConstraintEvidenceExposesStructuredProvenance(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("T", primitive("number"), "argument.left; argument.payload"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddLowerBoundAt("T", primitive("text"), "argument.right"); err != nil {
		t.Fatal(err)
	}
	_, err := constraints.Solve()
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Solve() error = %T %v, want *GenericConstraintError", err, err)
	}
	if len(constraintErr.Evidence) != 2 {
		t.Fatalf("evidence count = %d, want 2", len(constraintErr.Evidence))
	}
	first, second := constraintErr.Evidence[0], constraintErr.Evidence[1]
	if !reflect.DeepEqual(first.SourceSegments, []string{"argument.left", "argument.payload"}) {
		t.Fatalf("first source segments = %#v", first.SourceSegments)
	}
	if !reflect.DeepEqual(second.SourceSegments, []string{"argument.right"}) {
		t.Fatalf("second source segments = %#v", second.SourceSegments)
	}
	if !reflect.DeepEqual(first.PropagationSteps, []string{"T"}) {
		t.Fatalf("first propagation steps = %#v, want [T]", first.PropagationSteps)
	}
	if first.SourcePath != "argument.left; argument.payload" || first.PropagationPath != "T" {
		t.Fatalf("compatibility provenance strings changed: %+v", first)
	}
	if len(first.PropagationEdges) != 0 {
		t.Fatalf("seed evidence should not contain propagation edges: %+v", first.PropagationEdges)
	}
}

func TestGenericConstraintEvidenceBuildsTypedPropagationEdges(t *testing.T) {
	evidence := genericConstraintEvidence(primitive("number"), "argument.value", "T -> U -> V", "lower")
	want := []GenericConstraintPropagationStep{
		{From: "T", To: "U", RelationSub: "T", RelationSuper: "U", BoundKind: "lower"},
		{From: "U", To: "V", RelationSub: "U", RelationSuper: "V", BoundKind: "lower"},
	}
	if !reflect.DeepEqual(evidence.PropagationEdges, want) {
		t.Fatalf("propagation edges = %#v, want %#v", evidence.PropagationEdges, want)
	}
	upper := genericConstraintEvidence(primitive("number"), "result.value", "V -> U", "upper")
	if len(upper.PropagationEdges) != 1 ||
		!reflect.DeepEqual(upper.PropagationEdges[0], GenericConstraintPropagationStep{From: "V", To: "U", RelationSub: "U", RelationSuper: "V", BoundKind: "upper"}) {
		t.Fatalf("upper propagation edge = %#v", upper.PropagationEdges)
	}
}

func TestGenericConstraintDiagnosticClonesStructuredProvenance(t *testing.T) {
	evidence := GenericConstraintEvidence{
		Type: primitive("number"),
		SourcePath: "argument.value; result.value",
		SourceSegments: []string{"argument.value", "result.value"},
		PropagationPath: "T -> U",
		PropagationSteps: []string{"T", "U"},
		PropagationEdges: []GenericConstraintPropagationStep{{From: "T", To: "U", RelationSub: "T", RelationSuper: "U", BoundKind: "lower"}},
		BoundKind: "lower",
	}
	constraintErr := &GenericConstraintError{Evidence: []GenericConstraintEvidence{evidence}}
	diagnostic := constraintErr.Diagnostic()
	diagnostic.Evidence[0].SourceSegments[0] = "mutated"
	diagnostic.Evidence[0].PropagationSteps[0] = "mutated"
	diagnostic.Evidence[0].PropagationEdges[0].From = "mutated"
	if constraintErr.Evidence[0].SourceSegments[0] != "argument.value" {
		t.Fatal("diagnostic source segments alias solver evidence")
	}
	if constraintErr.Evidence[0].PropagationSteps[0] != "T" {
		t.Fatal("diagnostic propagation steps alias solver evidence")
	}
	if constraintErr.Evidence[0].PropagationEdges[0].From != "T" {
		t.Fatal("diagnostic propagation edges alias solver evidence")
	}
}


func TestGenericConstraintRelationIdentityAndLocationReachDiagnostics(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddLowerBoundAt("A", primitive("number"), "argument.value"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddUpperBoundAt("B", primitive("text"), "declared.result"); err != nil {
		t.Fatal(err)
	}
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatal(err)
	}
	beforeLocation := constraints.Fingerprint()
	location := &SourceSpan{
		File: "query.m", Start: 12, End: 24,
		StartLine: 2, StartColumn: 3, EndLine: 2, EndColumn: 15,
	}
	if err := constraints.AddSubtypeRelationAt("A", "B", location); err != nil {
		t.Fatal(err)
	}
	if got := constraints.Fingerprint(); got == beforeLocation {
		t.Fatal("adding relation source location must change the constraint fingerprint")
	}

	snapshot := constraints.GraphSnapshot()
	if len(snapshot.Edges) != 1 {
		t.Fatalf("graph edges = %d, want 1", len(snapshot.Edges))
	}
	edge := snapshot.Edges[0]
	if edge.ID == "" || edge.Location == nil || *edge.Location != *location {
		t.Fatalf("graph edge did not retain relation identity/location: %+v", edge)
	}
	snapshot.Edges[0].Location.File = "mutated.m"
	if got := constraints.GraphSnapshot().Edges[0].Location.File; got != "query.m" {
		t.Fatalf("graph snapshot location mutation leaked into constraint set: %q", got)
	}

	_, err := constraints.Solve()
	constraintErr, ok := err.(*GenericConstraintError)
	if !ok {
		t.Fatalf("Solve error = %T %v, want *GenericConstraintError", err, err)
	}
	var lower, upper *GenericConstraintEvidence
	for evidenceIndex := range constraintErr.Evidence {
		evidence := &constraintErr.Evidence[evidenceIndex]
		if evidence.BoundKind == "lower" {
			lower = evidence
		}
		if evidence.BoundKind == "upper" {
			upper = evidence
		}
	}
	if lower == nil || upper == nil {
		t.Fatalf("expected lower and upper evidence, got %+v", constraintErr.Evidence)
	}
	if lower.SourcePath != "argument.value" || lower.PropagationPath != "A" || len(lower.PropagationEdges) != 0 {
		t.Fatalf("lower seed evidence = %+v", *lower)
	}
	if len(upper.PropagationEdges) != 1 {
		t.Fatalf("upper propagation edge count = %d, want 1 (%+v)", len(upper.PropagationEdges), upper)
	}
	edgeStep := upper.PropagationEdges[0]
	if edgeStep.RelationID != edge.ID || edgeStep.From != "B" || edgeStep.To != "A" ||
		edgeStep.RelationSub != "A" || edgeStep.RelationSuper != "B" {
		t.Fatalf("upper propagation edge = %+v", edgeStep)
	}
	if edgeStep.RelationLocation == nil || *edgeStep.RelationLocation != *location {
		t.Fatalf("propagation edge lost relation location: %+v", edgeStep)
	}

	diagnostic := constraintErr.Diagnostic()
	mutated := false
	for evidenceIndex := range diagnostic.Evidence {
		edges := diagnostic.Evidence[evidenceIndex].PropagationEdges
		if len(edges) == 0 {
			continue
		}
		edges[0].RelationLocation.File = "diagnostic-mutated.m"
		mutated = true
	}
	if !mutated {
		t.Fatal("diagnostic evidence omitted propagated relation edges")
	}
	for _, evidence := range constraintErr.Evidence {
		for _, propagation := range evidence.PropagationEdges {
			if propagation.RelationLocation != nil && propagation.RelationLocation.File != "query.m" {
				t.Fatalf("diagnostic snapshot aliases solver relation location: %+v", propagation)
			}
		}
	}
}

func TestGenericConstraintRelationIdentityIsStableAcrossLocationEnrichment(t *testing.T) {
	constraints := NewGenericConstraintSet()
	if err := constraints.AddSubtypeRelation("A", "B"); err != nil {
		t.Fatal(err)
	}
	first := constraints.GraphSnapshot().Edges[0]
	location := &SourceSpan{File: "query.m", Start: 1, End: 2}
	if err := constraints.AddSubtypeRelationAt("A", "B", location); err != nil {
		t.Fatal(err)
	}
	second := constraints.GraphSnapshot().Edges[0]
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("relation identity changed after location enrichment: %q -> %q", first.ID, second.ID)
	}
	if second.Location == nil || *second.Location != *location {
		t.Fatalf("enriched relation location = %+v, want %+v", second.Location, location)
	}
	clone := constraints.Clone()
	clone.relations[0].Location.File = "clone.m"
	if got := constraints.relations[0].Location.File; got != "query.m" {
		t.Fatalf("cloned relation location aliases original: %q", got)
	}
}


func TestGenericConstraintRelationIndexRetainsCanonicalRelation(t *testing.T) {
	location := SourceSpan{File: "query.m", Start: 4, End: 9}
	relation := GenericTypeRelation{
		Sub: "A", Super: "B", ID: "relation-A-B",
		Location: &location, Locations: []SourceSpan{location},
		Origins: []GenericRelationOrigin{{ID: "origin-A-B", Location: location}},
	}
	relations := []GenericTypeRelation{relation}
	index := indexGenericConstraintRelations(relations)
	key := genericConstraintRelationKey{sub: "A", super: "B"}
	got, ok := index[key]
	if !ok {
		t.Fatal("relation index lost the directed relation")
	}
	if got != &relations[0] {
		t.Fatal("relation index must retain a reference instead of copying relation values")
	}
	evidence := genericConstraintEvidenceWithIndex(
		primitive("number"), "argument.value", "A -> B", "lower", index,
	)
	if len(evidence.PropagationEdges) != 1 {
		t.Fatalf("propagation edges = %d, want 1", len(evidence.PropagationEdges))
	}
	edge := evidence.PropagationEdges[0]
	if edge.RelationID != relation.ID || edge.RelationLocation == nil || *edge.RelationLocation != location {
		t.Fatalf("indexed relation metadata was not preserved: %+v", edge)
	}
	if len(edge.RelationOrigins) != 1 || edge.RelationOrigins[0].ID != "origin-A-B" {
		t.Fatalf("indexed relation origins = %+v", edge.RelationOrigins)
	}
}


func TestGenericConstraintEvidenceDetachesIndexedRelationMetadata(t *testing.T) {
	primary := SourceSpan{File: "decl.m", Start: 10, End: 18}
	secondary := SourceSpan{File: "decl.m", Start: 30, End: 38}
	relations := []GenericTypeRelation{{
		Sub: "A", Super: "B", ID: "relation-A-B",
		Location: &primary,
		Locations: []SourceSpan{primary, secondary},
		Origins: []GenericRelationOrigin{{ID: "origin-primary", Location: primary}},
	}}
	index := indexGenericConstraintRelations(relations)
	evidence := genericConstraintEvidenceWithIndex(
		primitive("number"), "argument.value", "A -> B", "lower", index,
	)

	// Mutating the source graph after evidence construction must not mutate
	// the detached diagnostic payload.
	relations[0].ID = "mutated-relation"
	relations[0].Location.File = "mutated.m"
	relations[0].Locations[0].File = "mutated.m"
	relations[0].Origins[0].ID = "mutated-origin"

	if len(evidence.PropagationEdges) != 1 {
		t.Fatalf("propagation edges = %d, want 1", len(evidence.PropagationEdges))
	}
	edge := evidence.PropagationEdges[0]
	if edge.RelationID != "relation-A-B" {
		t.Fatalf("relation identity aliased source graph: %q", edge.RelationID)
	}
	if edge.RelationLocation == nil || edge.RelationLocation.File != "decl.m" {
		t.Fatalf("primary location aliased source graph: %+v", edge.RelationLocation)
	}
	if len(edge.RelationLocations) != 2 || edge.RelationLocations[0].File != "decl.m" {
		t.Fatalf("relation locations aliased source graph: %+v", edge.RelationLocations)
	}
	if len(edge.RelationOrigins) != 1 || edge.RelationOrigins[0].ID != "origin-primary" {
		t.Fatalf("relation origins aliased source graph: %+v", edge.RelationOrigins)
	}
}


func TestGenericConstraintRelationIndexIsSkippedWithoutPropagationHops(t *testing.T) {
	relations := []GenericTypeRelation{{
		Sub: "A", Super: "B", ID: "relation-A-B",
	}}
	if index := genericConstraintRelationIndexForPaths(relations, "A", "B"); index != nil {
		t.Fatalf("direct evidence unexpectedly allocated a relation index: %#v", index)
	}
	index := genericConstraintRelationIndexForPaths(relations, "A -> B")
	if len(index) != 1 {
		t.Fatalf("propagated evidence index size = %d, want 1", len(index))
	}
	direct := genericConstraintEvidenceWithIndex(
		primitive("number"), "argument", "A", "lower", nil,
	)
	if len(direct.PropagationEdges) != 0 {
		t.Fatalf("direct evidence has propagation edges: %+v", direct.PropagationEdges)
	}
	propagated := genericConstraintEvidenceWithIndex(
		primitive("number"), "argument", "A -> B", "lower", index,
	)
	if len(propagated.PropagationEdges) != 1 ||
		propagated.PropagationEdges[0].RelationID != "relation-A-B" {
		t.Fatalf("propagated evidence lost relation metadata: %+v", propagated.PropagationEdges)
	}
}

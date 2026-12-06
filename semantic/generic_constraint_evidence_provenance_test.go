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
	if len(upper.PropagationEdges) != 1 || upper.PropagationEdges[0] != (GenericConstraintPropagationStep{From: "V", To: "U", RelationSub: "U", RelationSuper: "V", BoundKind: "upper"}) {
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

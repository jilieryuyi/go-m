package runtime

import (
	"reflect"
	"testing"
)

func TestCompactTableLineageGraphRevisionImpactPreservesSchedulingSets(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"out_a", "out_b", "out_c"},
		FinalStateAffectedOutputs: []string{"out_b"},
		Transitions: []TableLineageGraphDiff{{}, {}, {}},
		Before: TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out_a"}}},
		After: TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out_b"}}},
	}
	got := CompactTableLineageGraphRevisionImpact(impact)
	if got.TransitionCount != 3 {
		t.Fatalf("transition count = %d, want 3", got.TransitionCount)
	}
	if !reflect.DeepEqual(got.TouchedOutputs, []string{"out_a", "out_b", "out_c"}) {
		t.Fatalf("touched outputs = %v", got.TouchedOutputs)
	}
	if !reflect.DeepEqual(got.NetAffectedOutputs, []string{"out_b"}) {
		t.Fatalf("net outputs = %v", got.NetAffectedOutputs)
	}
	if !reflect.DeepEqual(got.TransientOnlyOutputs, []string{"out_a", "out_c"}) {
		t.Fatalf("transient-only outputs = %v", got.TransientOnlyOutputs)
	}
	got.TouchedOutputs[0] = "mutated"
	if impact.AffectedOutputs[0] != "out_a" {
		t.Fatal("compact summary aliases the original touched-output slice")
	}
}

func TestCompactTableLineageGraphRevisionImpactWithNoTransientOutputs(t *testing.T) {
	impact := TableLineageGraphRevisionImpact{
		AffectedOutputs: []string{"out_a", "out_b"},
		FinalStateAffectedOutputs: []string{"out_a", "out_b"},
		Transitions: []TableLineageGraphDiff{{}},
	}
	got := CompactTableLineageGraphRevisionImpact(impact)
	if len(got.TransientOnlyOutputs) != 0 {
		t.Fatalf("transient-only outputs = %v, want empty", got.TransientOnlyOutputs)
	}
}

func TestCompactTableLineageGraphRevisionImpactEmpty(t *testing.T) {
	got := CompactTableLineageGraphRevisionImpact(TableLineageGraphRevisionImpact{})
	if got.TransitionCount != 0 || len(got.TouchedOutputs) != 0 ||
		len(got.NetAffectedOutputs) != 0 || len(got.TransientOnlyOutputs) != 0 {
		t.Fatalf("empty compact summary = %#v", got)
	}
}

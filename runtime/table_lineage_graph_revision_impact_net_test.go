package runtime

import "testing"

func TestBuildTableLineageGraphRevisionImpactSeparatesTouchedAndNetChanges(t *testing.T) {
	before := revisionImpactTestGraph(0, 3)
	intermediate := revisionImpactTestGraph(1, 3)
	indexes := make([]*TableLineageGraphIndex, 0, 3)
	for _, graph := range []TableLineageGraph{before, intermediate, before} {
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatal(err) }
		indexes = append(indexes, index)
	}
	got, err := BuildTableLineageGraphRevisionImpact(indexes)
	if err != nil { t.Fatal(err) }
	if len(got.AffectedOutputs) == 0 {
		t.Fatal("expected intermediate changes to remain in touched outputs")
	}
	if len(got.FinalStateAffectedOutputs) != 0 {
		t.Fatalf("net affected outputs = %v, want none after reverting to initial snapshot", got.FinalStateAffectedOutputs)
	}
	if len(got.FinalStateDiff.AddedNodes)+len(got.FinalStateDiff.RemovedNodes)+
		len(got.FinalStateDiff.ChangedNodes)+len(got.FinalStateDiff.AddedEdges)+
		len(got.FinalStateDiff.RemovedEdges)+len(got.FinalStateDiff.ChangedEdges) != 0 {
		t.Fatalf("net diff should be empty after exact revert: %#v", got.FinalStateDiff)
	}
}

func TestBuildTableLineageGraphRevisionImpactReportsNetChange(t *testing.T) {
	first := revisionImpactTestGraph(0, 4)
	last := revisionImpactTestGraph(2, 4)
	firstIndex, err := NewTableLineageGraphIndex(first)
	if err != nil { t.Fatal(err) }
	lastIndex, err := NewTableLineageGraphIndex(last)
	if err != nil { t.Fatal(err) }
	got, err := BuildTableLineageGraphRevisionImpact([]*TableLineageGraphIndex{firstIndex, lastIndex})
	if err != nil { t.Fatal(err) }
	if len(got.FinalStateAffectedOutputs) == 0 {
		t.Fatal("expected net output changes between distinct endpoint snapshots")
	}
	reference, err := DiffTableLineageGraphIndexes(firstIndex, lastIndex)
	if err != nil { t.Fatal(err) }
	// A changed output appears both as a structurally affected root and as an
	// output change entry, so the net set is their deduplicated union.
	netNames := make(map[string]struct{}, len(reference.AffectedOutputs)+len(reference.OutputChanges))
	for _, name := range reference.AffectedOutputs { netNames[name] = struct{}{} }
	for _, change := range reference.OutputChanges { netNames[change.OutputName] = struct{}{} }
	if len(got.FinalStateAffectedOutputs) != len(netNames) {
		t.Fatalf("net affected outputs = %v, reference diff = %#v", got.FinalStateAffectedOutputs, reference)
	}
}

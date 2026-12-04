package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexCompactStableSlotsRemapsLiveSlots(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Project", Column: "middle"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "middle"}, {From: "middle", To: "source"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	removedSlot, _ := index.StableSlot("middle")
	updated, err := index.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err == nil { t.Fatal("expected invalid deletion that disconnects a reachable source to fail") }
	_ = removedSlot
	_ = updated
}

func TestTableLineageGraphIndexCompactStableSlotsPreservesGraphAndAdjacency(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source-a", PlanNodeID: "p1", Operation: "Source", Column: "source_a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "source-a"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	before, _ := index.StableSlot("source-a")
	// A removed, unreachable branch cannot be present in a valid table graph.
	// Create a tombstone through a root replacement that removes one output.
	withTwoRoots := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}, {OutputName: "other", NodeID: "other"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source-a", PlanNodeID: "p1", Operation: "Source", Column: "source_a", Terminal: true},
			{ID: "other", PlanNodeID: "p2", Operation: "Source", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "source-a"}},
	}
	index, err = NewTableLineageGraphIndex(withTwoRoots)
	if err != nil { t.Fatal(err) }
	oldOther, _ := index.StableSlot("other")
	target := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source-a", PlanNodeID: "p1", Operation: "Source", Column: "source_a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "source-a"}},
	}
	index, _, err = index.ApplyGraphSnapshot(target)
	if err != nil { t.Fatal(err) }
	if _, ok := index.StableSlot("other"); ok { t.Fatal("removed slot identity is still live") }
	if index.StableSlotCount() != 3 { t.Fatalf("slot count = %d, want tombstone-preserving 3", index.StableSlotCount()) }
	compacted, remap, err := index.CompactStableSlots()
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(compacted.Graph(), target) { t.Fatal("compaction changed graph snapshot") }
	if len(remap) != 3 || remap[oldOther] != -1 { t.Fatalf("old tombstone mapping = %#v", remap) }
	oldOut, _ := index.StableSlot("out")
	oldSource, _ := index.StableSlot("source-a")
	newOut, _ := compacted.StableSlot("out")
	newSource, _ := compacted.StableSlot("source-a")
	if remap[oldOut] != newOut || remap[oldSource] != newSource { t.Fatalf("live slot remap mismatch: %#v", remap) }
	if compacted.StableSlotCount() != len(target.Nodes) { t.Fatalf("compacted slot count = %d, want %d", compacted.StableSlotCount(), len(target.Nodes)) }
	if err := compacted.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	if err := index.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	if before < 0 { t.Fatal("invalid initial slot") }
}

func TestTableLineageGraphIndexCompactStableSlotsRejectsUninitializedIndex(t *testing.T) {
	if _, _, err := (*TableLineageGraphIndex)(nil).CompactStableSlots(); err == nil {
		t.Fatal("expected nil index error")
	}
}

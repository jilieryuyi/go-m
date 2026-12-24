package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestIndexedSubgraphMatchesReferenceAfterTombstoneAndCompaction(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "retired", NodeID: "retired"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "shared", PlanNodeID: "p2", Operation: "Join", Column: "shared"},
			{ID: "source", PlanNodeID: "p3", Operation: "Source", Column: "value", Terminal: true},
			{ID: "retired", PlanNodeID: "p4", Operation: "Source", Column: "retired", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "shared"},
			{From: "root_b", To: "shared"},
			{From: "shared", To: "source"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create base index: %v", err) }
	retiredSlot, ok := base.stableSlots["retired"]
	if !ok { t.Fatal("retired node has no initial stable slot") }

	patched, err := base.ApplyChanges(TableLineageGraphChangeSet{
		RemovedNodeIDs: []string{"retired"},
		AddedNodes: []ColumnLineageGraphNode{
			{ID: "fresh", PlanNodeID: "p5", Operation: "Source", Column: "fresh", Terminal: true},
		},
		AddedEdges: []ColumnLineageGraphEdge{
			{From: "root_b", To: "fresh", SourceInputIndex: 1, SourcePath: []string{"fresh"}},
		},
	})
	if err != nil { t.Fatalf("apply node patch: %v", err) }
	if _, exists := patched.stableSlots["retired"]; exists { t.Fatal("removed node remains in stable slot lookup") }
	if retiredSlot >= len(patched.slotIDs) || patched.slotIDs[retiredSlot] != "" { t.Fatalf("removed node slot %d was not retained as a tombstone: %#v", retiredSlot, patched.slotIDs) }

	assertParity := func(label string, index *TableLineageGraphIndex) {
		t.Helper()
		for _, names := range [][]string{{"out_a"}, {"out_b"}, {"out_b", "out_a"}} {
			want, err := index.graph.SubgraphForOutputs(names)
			if err != nil { t.Fatalf("%s reference %v: %v", label, names, err) }
			got, err := index.SubgraphForOutputs(names)
			if err != nil { t.Fatalf("%s indexed %v: %v", label, names, err) }
			if !reflect.DeepEqual(got, want) { t.Fatalf("%s indexed subgraph %v differs from reference", label, names) }
		}
	}
	assertParity("patched", patched)

	compacted, remap, err := patched.CompactStableSlots()
	if err != nil { t.Fatalf("compact stable slots: %v", err) }
	if retiredSlot >= len(remap) || remap[retiredSlot] != -1 { t.Fatalf("tombstone remap[%d] = %d, want -1", retiredSlot, remap[retiredSlot]) }
	if len(compacted.slotIDs) != len(compacted.graph.Nodes) { t.Fatalf("compacted slots = %d, live nodes = %d", len(compacted.slotIDs), len(compacted.graph.Nodes)) }
	if err := compacted.ValidateStableSlotMappings(); err != nil { t.Fatalf("validate compacted mappings: %v", err) }
	if err := compacted.ValidateStableSlotAdjacency(); err != nil { t.Fatalf("validate compacted adjacency: %v", err) }
	assertParity("compacted", compacted)

	if _, err := base.SubgraphForOutputs([]string{"out_a"}); err != nil { t.Fatalf("base immutable snapshot was affected by patch: %v", err) }
}

func TestIndexedSubgraphRemainsCorrectAcrossRepeatedNodeTombstones(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}, {OutputName: "spare", NodeID: "spare-0"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "value", Terminal: true},
			{ID: "spare-0", PlanNodeID: "p2", Operation: "Source", Column: "spare", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	for revision := 0; revision < 12; revision++ {
		currentID := fmt.Sprintf("spare-%d", revision)
		nextID := fmt.Sprintf("spare-%d", revision+1)
		roots := []TableLineageRoot{
			{OutputName: "out", NodeID: "root"},
			{OutputName: "spare", NodeID: nextID},
		}
		next, err := index.ApplyChanges(TableLineageGraphChangeSet{
			RemovedNodeIDs: []string{currentID},
			AddedNodes: []ColumnLineageGraphNode{{ID: nextID, PlanNodeID: "p", Operation: "Source", Column: "spare", Terminal: true}},
			Roots: &roots,
		})
		if err != nil { t.Fatalf("revision %d patch: %v", revision, err) }
		want, err := next.graph.SubgraphForOutputs([]string{"out"})
		if err != nil { t.Fatalf("revision %d reference: %v", revision, err) }
		got, err := next.SubgraphForOutputs([]string{"out"})
		if err != nil { t.Fatalf("revision %d indexed: %v", revision, err) }
		if !reflect.DeepEqual(got, want) { t.Fatalf("revision %d indexed result differs from reference", revision) }
		index = next
	}
}

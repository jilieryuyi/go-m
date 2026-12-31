package runtime

import (
	"reflect"
	"testing"
)

func TestAffectedOutputsForNodesUsesReverseStableSlotAdjacency(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out_b", NodeID: "root_b"}, {OutputName: "out_a", NodeID: "root_a"}, {OutputName: "unrelated", NodeID: "root_c"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_b", PlanNodeID: "p0", Operation: "Project", Column: "out_b"},
			{ID: "root_a", PlanNodeID: "p1", Operation: "Project", Column: "out_a"},
			{ID: "root_c", PlanNodeID: "p2", Operation: "Project", Column: "unrelated"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Join", Column: "shared"},
			{ID: "source", PlanNodeID: "p4", Operation: "Source", Column: "value", Terminal: true},
			{ID: "other", PlanNodeID: "p5", Operation: "Source", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_b", To: "shared"},
			{From: "root_a", To: "shared"},
			{From: "shared", To: "source"},
			{From: "root_c", To: "other"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("build index: %v", err) }
	got, err := index.AffectedOutputsForNodes([]string{"source"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got, []string{"out_b", "out_a"}) { t.Fatalf("affected outputs = %#v, want [out_b out_a]", got) }
	got, err = index.AffectedOutputsForNodes([]string{"source", "shared", "source"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got, []string{"out_b", "out_a"}) { t.Fatalf("deduplicated affected outputs = %#v", got) }
	got, err = index.AffectedOutputsForNodes([]string{"root_c"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got, []string{"unrelated"}) { t.Fatalf("root self-match = %#v", got) }
}

func TestAffectedOutputsForNodesSurvivesStableSlotTombstones(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "value", Terminal: true},
			{ID: "retired", PlanNodeID: "p2", Operation: "Source", Column: "retired", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	patched, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"retired"}})
	if err != nil { t.Fatal(err) }
	got, err := patched.AffectedOutputsForNodes([]string{"source"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got, []string{"out"}) { t.Fatalf("affected outputs after tombstone = %#v", got) }
	if _, err := patched.AffectedOutputsForNodes([]string{"retired"}); err == nil { t.Fatal("removed node unexpectedly remained queryable") }
	compacted, _, err := patched.CompactStableSlots()
	if err != nil { t.Fatal(err) }
	got, err = compacted.AffectedOutputsForNodes([]string{"source"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got, []string{"out"}) { t.Fatalf("affected outputs after compaction = %#v", got) }
}

func TestAffectedOutputsForNodesRejectsInvalidInput(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}}, Nodes: []ColumnLineageGraphNode{{ID: "out", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}}})
	if err != nil { t.Fatal(err) }
	for _, input := range [][]string{nil, {}, {""}, {"missing"}} {
		if _, err := index.AffectedOutputsForNodes(input); err == nil { t.Fatalf("input %#v unexpectedly succeeded", input) }
	}
	var nilIndex *TableLineageGraphIndex
	if _, err := nilIndex.AffectedOutputsForNodes([]string{"out"}); err == nil { t.Fatal("nil index unexpectedly succeeded") }
}

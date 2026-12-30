package runtime

import (
	"reflect"
	"testing"
)

func TestImpactSubgraphForNodesBatchesChangedSources(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out_a", NodeID: "root_a"}, {OutputName: "out_b", NodeID: "root_b"}, {OutputName: "out_c", NodeID: "root_c"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "root_c", PlanNodeID: "p2", Operation: "Project", Column: "out_c"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Join", Column: "shared"},
			{ID: "source_a", PlanNodeID: "p4", Operation: "Source", Column: "a", Terminal: true},
			{ID: "source_b", PlanNodeID: "p5", Operation: "Source", Column: "b", Terminal: true},
			{ID: "source_c", PlanNodeID: "p6", Operation: "Source", Column: "c", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root_a", To: "shared"}, {From: "root_b", To: "shared"}, {From: "shared", To: "source_a"}, {From: "root_c", To: "source_c"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	changed := []string{"source_a", "shared", "source_a"}
	got, err := index.ImpactSubgraphForNodes(changed)
	if err != nil { t.Fatal(err) }
	wantOutputs := []string{"out_a", "out_b"}
	if !reflect.DeepEqual(got.AffectedOutputs, wantOutputs) { t.Fatalf("affected outputs = %#v, want %#v", got.AffectedOutputs, wantOutputs) }
	want, err := index.SubgraphForOutputs(wantOutputs)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.Subgraph, want) { t.Fatalf("impact subgraph differs:\n got %#v\nwant %#v", got.Subgraph, want) }
	if !reflect.DeepEqual(got.NodeIDs, changed) { t.Fatalf("changed node IDs = %#v", got.NodeIDs) }
	changed[0] = "caller_mutation"
	if got.NodeIDs[0] != "source_a" { t.Fatal("result aliases caller node ID slice") }
}

func TestImpactSubgraphForNodesReturnsEmptySubgraphWhenNoOutputAffected(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "src", Terminal: true},
			{ID: "orphan", PlanNodeID: "p2", Operation: "Source", Column: "orphan", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	got, err := index.ImpactSubgraphForNodes([]string{"orphan"})
	if err != nil { t.Fatal(err) }
	if len(got.AffectedOutputs) != 0 || len(got.Subgraph.Roots) != 0 || len(got.Subgraph.Nodes) != 0 || len(got.Subgraph.Edges) != 0 {
		t.Fatalf("expected empty impact, got %#v", got)
	}
}

func TestImpactSubgraphForNodesRejectsInvalidBatch(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}}, Nodes: []ColumnLineageGraphNode{{ID: "out", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}}})
	if err != nil { t.Fatal(err) }
	for _, ids := range [][]string{nil, {}, {""}, {"missing"}} {
		if _, err := index.ImpactSubgraphForNodes(ids); err == nil { t.Fatalf("input %#v unexpectedly succeeded", ids) }
	}
}

package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphSubgraphForOutputsKeepsSharedDependencies(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "out_c", NodeID: "root_c"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p1", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p2", Operation: "Project", Column: "out_b"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Join", Column: "shared"},
			{ID: "source_a", PlanNodeID: "s1", Operation: "Source", Column: "a", Terminal: true},
			{ID: "root_c", PlanNodeID: "p4", Operation: "Project", Column: "out_c"},
			{ID: "source_c", PlanNodeID: "s2", Operation: "Source", Column: "c", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "shared"},
			{From: "root_b", To: "shared"},
			{From: "shared", To: "source_a"},
			{From: "root_c", To: "source_c"},
		},
	}
	got, err := graph.SubgraphForOutputs([]string{"out_b", "out_a"})
	if err != nil { t.Fatal(err) }
	want := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "out_a", NodeID: "root_a"},
		},
		Nodes: graph.Nodes[:4],
		Edges: graph.Edges[:3],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("subgraph = %#v, want %#v", got, want)
	}
	if err := got.Validate(); err != nil { t.Fatalf("subgraph invalid: %v", err) }
}

func TestTableLineageGraphSubgraphForOutputsIsDetachedAndDeterministic(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p1", Operation: "Project", Column: "out", SourcePath: []string{"nested"}},
			{ID: "leaf", PlanNodeID: "s1", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "leaf", SourcePath: []string{"nested"}, References: []ColumnDependencyReference{{Column: "value"}}}},
	}
	first, err := graph.SubgraphForOutputs([]string{"out"})
	if err != nil { t.Fatal(err) }
	second, err := graph.SubgraphForOutputs([]string{"out"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(first, second) { t.Fatalf("repeated extraction is not deterministic") }
	first.Nodes[0].SourcePath[0] = "mutated"
	first.Edges[0].SourcePath[0] = "mutated"
	first.Edges[0].References[0].Column = "mutated"
	if graph.Nodes[0].SourcePath[0] != "nested" || graph.Edges[0].SourcePath[0] != "nested" || graph.Edges[0].References[0].Column != "value" {
		t.Fatalf("subgraph aliases source graph")
	}
}

func TestTableLineageGraphSubgraphForOutputsRejectsInvalidSelection(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p1", Operation: "Source", Column: "out", Terminal: true}},
	}
	for _, names := range [][]string{nil, {}, {""}, {"missing"}, {"out", "out"}} {
		if _, err := graph.SubgraphForOutputs(names); err == nil {
			t.Fatalf("selection %#v unexpectedly succeeded", names)
		}
	}
}

func TestTableLineageGraphIndexSubgraphForOutputsMatchesGraph(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p1", Operation: "Project", Column: "out"},
			{ID: "leaf", PlanNodeID: "s1", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "leaf"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	fromGraph, err := graph.SubgraphForOutputs([]string{"out"})
	if err != nil { t.Fatal(err) }
	fromIndex, err := index.SubgraphForOutputs([]string{"out"})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(fromIndex, fromGraph) { t.Fatalf("indexed subgraph differs: %#v != %#v", fromIndex, fromGraph) }
	if _, err := (*TableLineageGraphIndex)(nil).SubgraphForOutputs([]string{"out"}); err == nil {
		t.Fatalf("nil index unexpectedly succeeded")
	}
}

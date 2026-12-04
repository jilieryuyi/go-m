package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexSubgraphUsesIndexedAdjacency(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "unused", NodeID: "isolated"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p1", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p2", Operation: "Project", Column: "out_b"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Join", Column: "shared"},
			{ID: "leaf", PlanNodeID: "s1", Operation: "Source", Column: "value", Terminal: true},
			{ID: "isolated", PlanNodeID: "s2", Operation: "Source", Column: "unused", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "shared"},
			{From: "root_b", To: "shared"},
			{From: "shared", To: "leaf"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}

	for _, names := range [][]string{{"out_b", "out_a"}, {"out_a"}, {"unused"}} {
		want, err := index.graph.SubgraphForOutputs(names)
		if err != nil {
			t.Fatalf("reference subgraph %v: %v", names, err)
		}
		got, err := index.SubgraphForOutputs(names)
		if err != nil {
			t.Fatalf("indexed subgraph %v: %v", names, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("indexed subgraph %v differs from reference:
 got: %#v
want: %#v", names, got, want)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("indexed subgraph %v is invalid: %v", names, err)
		}
	}

	got, err := index.SubgraphForOutputs([]string{"out_a"})
	if err != nil {
		t.Fatal(err)
	}
	got.Nodes[0].ID = "mutated"
	got.Edges[0].From = "mutated"
	if index.graph.Nodes[0].ID != "root_a" || index.graph.Edges[0].From != "root_a" {
		t.Fatal("indexed subgraph aliases immutable index snapshot")
	}
}

func TestTableLineageGraphIndexSubgraphRejectsInvalidSelections(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p1", Operation: "Source", Column: "out", Terminal: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, names := range [][]string{nil, {}, {""}, {"missing"}, {"out", "out"}} {
		if _, err := index.SubgraphForOutputs(names); err == nil {
			t.Fatalf("selection %#v unexpectedly succeeded", names)
		}
	}
	if _, err := (*TableLineageGraphIndex)(nil).SubgraphForOutputs([]string{"out"}); err == nil {
		t.Fatal("nil index unexpectedly succeeded")
	}
}

func BenchmarkTableLineageGraphSubgraph(b *testing.B) {
	graph := makeLineageImpactChainGraph(1024)
	graph.Roots = append(graph.Roots,
		TableLineageRoot{OutputName: "middle", NodeID: "node-512"},
		TableLineageRoot{OutputName: "quarter", NodeID: "node-256"},
	)
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatal(err)
	}
	names := []string{"result", "middle", "quarter"}

	b.Run("map-reference", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			if _, err := graph.SubgraphForOutputs(names); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("indexed-slots", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			if _, err := index.SubgraphForOutputs(names); err != nil {
				b.Fatal(err)
			}
		}
	})
}

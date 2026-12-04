package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphIndexImpactSubgraphMatchesReference(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "changed", NodeID: "out"}, {OutputName: "stable", NodeID: "stable"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "changed"},
			{ID: "stable", PlanNodeID: "p2", Operation: "Project", Column: "stable"},
			{ID: "old", PlanNodeID: "s1", Operation: "Source", Column: "old", Terminal: true},
			{ID: "stable-source", PlanNodeID: "s2", Operation: "Source", Column: "stable_value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "old"}, {From: "stable", To: "stable-source"}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "changed", NodeID: "out"}, {OutputName: "stable", NodeID: "stable"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "changed"},
			{ID: "stable", PlanNodeID: "p2", Operation: "Project", Column: "stable"},
			{ID: "new", PlanNodeID: "s3", Operation: "Source", Column: "new", Terminal: true},
			{ID: "stable-source", PlanNodeID: "s2", Operation: "Source", Column: "stable_value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "new"}, {From: "stable", To: "stable-source"}},
	}
	beforeIndex, err := NewTableLineageGraphIndex(before)
	if err != nil { t.Fatalf("build before index: %v", err) }
	afterIndex, err := NewTableLineageGraphIndex(after)
	if err != nil { t.Fatalf("build after index: %v", err) }
	want, err := BuildTableLineageGraphImpactSubgraph(before, after)
	if err != nil { t.Fatalf("reference impact: %v", err) }
	got, err := BuildTableLineageGraphIndexImpactSubgraph(beforeIndex, afterIndex)
	if err != nil { t.Fatalf("indexed impact: %v", err) }
	if !reflect.DeepEqual(got, want) { t.Fatalf("indexed impact differs from reference:\n got: %#v\nwant: %#v", got, want) }
	got.Before.Nodes[0].ID = "mutated"
	if beforeIndex.graph.Nodes[0].ID != "out" { t.Fatal("indexed impact aliases before snapshot") }
}

func TestBuildTableLineageGraphIndexImpactSubgraphIncludesAddedAndRemovedOutputs(t *testing.T) {
	before, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "removed", NodeID: "removed"}}, Nodes: []ColumnLineageGraphNode{{ID: "removed", PlanNodeID: "s1", Operation: "Source", Column: "removed", Terminal: true}}})
	if err != nil { t.Fatal(err) }
	after, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "added", NodeID: "added"}}, Nodes: []ColumnLineageGraphNode{{ID: "added", PlanNodeID: "s2", Operation: "Source", Column: "added", Terminal: true}}})
	if err != nil { t.Fatal(err) }
	got, err := BuildTableLineageGraphIndexImpactSubgraph(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.AffectedOutputs, []string{"added", "removed"}) { t.Fatalf("affected outputs = %#v", got.AffectedOutputs) }
	if len(got.Before.Roots) != 1 || got.Before.Roots[0].OutputName != "removed" { t.Fatalf("before roots = %#v", got.Before.Roots) }
	if len(got.After.Roots) != 1 || got.After.Roots[0].OutputName != "added" { t.Fatalf("after roots = %#v", got.After.Roots) }
}

func TestBuildTableLineageGraphIndexImpactSubgraphRejectsNilIndexes(t *testing.T) {
	valid, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}}, Nodes: []ColumnLineageGraphNode{{ID: "out", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}}})
	if err != nil { t.Fatal(err) }
	if _, err := BuildTableLineageGraphIndexImpactSubgraph(nil, valid); err == nil { t.Fatal("nil before index unexpectedly succeeded") }
	if _, err := BuildTableLineageGraphIndexImpactSubgraph(valid, nil); err == nil { t.Fatal("nil after index unexpectedly succeeded") }
}

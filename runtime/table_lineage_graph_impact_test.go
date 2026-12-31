package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphImpactSubgraphExtractsChangedOutputClosure(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "changed", NodeID: "out"}, {OutputName: "stable", NodeID: "stable"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "changed"},
			{ID: "stable", PlanNodeID: "p2", Operation: "Project", Column: "stable"},
			{ID: "old", PlanNodeID: "s1", Operation: "Source", Column: "old", Terminal: true},
			{ID: "stable-source", PlanNodeID: "s2", Operation: "Source", Column: "stable_value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "old"},
			{From: "stable", To: "stable-source"},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "changed", NodeID: "out"}, {OutputName: "stable", NodeID: "stable"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "changed"},
			{ID: "stable", PlanNodeID: "p2", Operation: "Project", Column: "stable"},
			{ID: "new", PlanNodeID: "s3", Operation: "Source", Column: "new", Terminal: true},
			{ID: "stable-source", PlanNodeID: "s2", Operation: "Source", Column: "stable_value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "new"},
			{From: "stable", To: "stable-source"},
		},
	}
	impact, err := BuildTableLineageGraphImpactSubgraph(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(impact.AffectedOutputs, []string{"changed"}) {
		t.Fatalf("affected outputs = %#v, want [changed]", impact.AffectedOutputs)
	}
	if len(impact.Before.Roots) != 1 || impact.Before.Roots[0].OutputName != "changed" ||
		len(impact.After.Roots) != 1 || impact.After.Roots[0].OutputName != "changed" {
		t.Fatalf("impact subgraphs include unrelated roots: before=%#v after=%#v", impact.Before.Roots, impact.After.Roots)
	}
	if len(impact.Before.Nodes) != 2 || impact.Before.Nodes[1].ID != "old" ||
		len(impact.After.Nodes) != 2 || impact.After.Nodes[1].ID != "new" {
		t.Fatalf("unexpected before/after dependency closures: before=%#v after=%#v", impact.Before.Nodes, impact.After.Nodes)
	}
	if err := impact.Before.Validate(); err != nil { t.Fatalf("invalid before subgraph: %v", err) }
	if err := impact.After.Validate(); err != nil { t.Fatalf("invalid after subgraph: %v", err) }
}

func TestBuildTableLineageGraphImpactSubgraphIncludesAddedAndRemovedOutputs(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "removed", NodeID: "removed"}},
		Nodes: []ColumnLineageGraphNode{{ID: "removed", PlanNodeID: "s1", Operation: "Source", Column: "removed", Terminal: true}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "added", NodeID: "added"}},
		Nodes: []ColumnLineageGraphNode{{ID: "added", PlanNodeID: "s2", Operation: "Source", Column: "added", Terminal: true}},
	}
	impact, err := BuildTableLineageGraphImpactSubgraph(before, after)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(impact.AffectedOutputs, []string{"added", "removed"}) {
		t.Fatalf("affected outputs = %#v, want [added removed]", impact.AffectedOutputs)
	}
	if len(impact.Before.Roots) != 1 || impact.Before.Roots[0].OutputName != "removed" {
		t.Fatalf("before snapshot does not contain removed output: %#v", impact.Before.Roots)
	}
	if len(impact.After.Roots) != 1 || impact.After.Roots[0].OutputName != "added" {
		t.Fatalf("after snapshot does not contain added output: %#v", impact.After.Roots)
	}
}

func TestBuildTableLineageGraphImpactSubgraphIsDetached(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "value", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "value"},
			{ID: "source", PlanNodeID: "s1", Operation: "Source", Column: "source", Terminal: true, SourcePath: []string{"nested"}},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "source", SourcePath: []string{"nested"}, References: []ColumnDependencyReference{{Column: "source"}}}},
	}
	after := cloneTableLineageGraph(before)
	after.Nodes[1].SourcePath[0] = "changed"
	after.Edges[0].References[0].Column = "changed"
	impact, err := BuildTableLineageGraphImpactSubgraph(before, after)
	if err != nil { t.Fatal(err) }
	if len(impact.AffectedOutputs) != 1 || impact.AffectedOutputs[0] != "value" {
		t.Fatalf("expected source metadata change to affect output: %#v", impact.AffectedOutputs)
	}
	impact.Before.Nodes[1].SourcePath[0] = "mutated"
	impact.After.Edges[0].References[0].Column = "mutated"
	if before.Nodes[1].SourcePath[0] != "nested" || after.Edges[0].References[0].Column != "changed" {
		t.Fatalf("impact subgraph aliases input snapshots")
	}
}

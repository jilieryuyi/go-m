package runtime

import (
	"reflect"
	"testing"
)

func TestApplyGraphSnapshotWithImpactMatchesStandaloneImpact(t *testing.T) {
	beforeGraph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "source_old", PlanNodeID: "s0", Operation: "Source", Column: "old", Terminal: true},
			{ID: "source_stable", PlanNodeID: "s1", Operation: "Source", Column: "stable", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "source_old"},
			{From: "root_b", To: "source_stable"},
		},
	}
	afterGraph := TableLineageGraph{
		Roots: append([]TableLineageRoot(nil), beforeGraph.Roots...),
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "source_new", PlanNodeID: "s2", Operation: "Source", Column: "new", Terminal: true},
			{ID: "source_stable", PlanNodeID: "s1", Operation: "Source", Column: "stable", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "source_new"},
			{From: "root_b", To: "source_stable"},
		},
	}
	base, err := NewTableLineageGraphIndex(beforeGraph)
	if err != nil { t.Fatal(err) }
	next, impact, err := base.ApplyGraphSnapshotWithImpact(afterGraph)
	if err != nil { t.Fatalf("apply with impact: %v", err) }
	if !reflect.DeepEqual(next.Graph(), afterGraph) { t.Fatalf("next graph differs from target: %#v", next.Graph()) }
	want, err := BuildTableLineageGraphImpactSubgraph(beforeGraph, afterGraph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(impact, want) { t.Fatalf("impact differs from reference:\n got %#v\nwant %#v", impact, want) }
	if !reflect.DeepEqual(impact.AffectedOutputs, []string{"out_a"}) { t.Fatalf("affected outputs = %#v", impact.AffectedOutputs) }
	if len(base.Graph().Nodes) != 4 || base.Graph().Nodes[2].ID != "source_old" { t.Fatal("applying target mutated base snapshot") }
}

func TestApplyGraphSnapshotWithImpactNoopHasEmptyImpact(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{{ID: "root", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, impact, err := base.ApplyGraphSnapshotWithImpact(graph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), graph) { t.Fatal("no-op snapshot changed graph") }
	if len(impact.AffectedOutputs) != 0 || len(impact.Before.Roots) != 0 || len(impact.After.Roots) != 0 {
		t.Fatalf("no-op transition should have empty impact: %#v", impact)
	}

	// An explicitly empty edge slice is distinct from a nil edge slice in an
	// immutable snapshot. The clone/index/no-op path must preserve both forms.
	emptyEdgesGraph := graph
	emptyEdgesGraph.Edges = []ColumnLineageGraphEdge{}
	emptyEdgesBase, err := NewTableLineageGraphIndex(emptyEdgesGraph)
	if err != nil { t.Fatal(err) }
	emptyEdgesNext, emptyEdgesImpact, err := emptyEdgesBase.ApplyGraphSnapshotWithImpact(emptyEdgesGraph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(emptyEdgesNext.Graph(), emptyEdgesGraph) {
		t.Fatalf("no-op snapshot changed explicitly empty edge slice: %#v", emptyEdgesNext.Graph())
	}
	if len(emptyEdgesImpact.AffectedOutputs) != 0 || len(emptyEdgesImpact.Before.Roots) != 0 || len(emptyEdgesImpact.After.Roots) != 0 {
		t.Fatalf("explicit-empty no-op transition should have empty impact: %#v", emptyEdgesImpact)
	}
}

func TestApplyGraphSnapshotWithImpactRejectsInvalidReceiver(t *testing.T) {
	if _, _, err := (*TableLineageGraphIndex)(nil).ApplyGraphSnapshotWithImpact(TableLineageGraph{}); err == nil {
		t.Fatal("nil receiver unexpectedly succeeded")
	}
}

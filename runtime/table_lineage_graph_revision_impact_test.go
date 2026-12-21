package runtime

import (
	"reflect"
	"testing"
)

func TestBuildTableLineageGraphRevisionImpactCoalescesTransitions(t *testing.T) {
	graph0 := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out_a", NodeID: "root_a"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "source_a0", PlanNodeID: "s0", Operation: "Source", Column: "a0", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root_a", To: "source_a0"}},
	}
	graph1 := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "source_a1", PlanNodeID: "s1", Operation: "Source", Column: "a1", Terminal: true},
			{ID: "source_b", PlanNodeID: "s2", Operation: "Source", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "source_a1"},
			{From: "root_b", To: "source_b"},
		},
	}
	graph2 := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out_b", NodeID: "root_b"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "source_b2", PlanNodeID: "s3", Operation: "Source", Column: "b2", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root_b", To: "source_b2"}},
	}
	indexes := make([]*TableLineageGraphIndex, 0, 3)
	for _, graph := range []TableLineageGraph{graph0, graph1, graph2} {
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatal(err) }
		indexes = append(indexes, index)
	}
	got, err := BuildTableLineageGraphRevisionImpact(indexes)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(got.AffectedOutputs, []string{"out_a", "out_b"}) {
		t.Fatalf("affected outputs = %#v", got.AffectedOutputs)
	}
	if len(got.Transitions) != 2 {
		t.Fatalf("transition count = %d, want 2", len(got.Transitions))
	}
	if len(got.Before.Roots) != 1 || got.Before.Roots[0].OutputName != "out_a" {
		t.Fatalf("first snapshot impact roots = %#v", got.Before.Roots)
	}
	if len(got.After.Roots) != 1 || got.After.Roots[0].OutputName != "out_b" {
		t.Fatalf("last snapshot impact roots = %#v", got.After.Roots)
	}
	if len(got.Transitions[0].OutputChanges) == 0 || len(got.Transitions[1].OutputChanges) == 0 {
		t.Fatal("intermediate output addition/removal was not preserved in transition diffs")
	}
}

func TestBuildTableLineageGraphRevisionImpactRejectsInvalidInputs(t *testing.T) {
	if _, err := BuildTableLineageGraphRevisionImpact(nil); err == nil { t.Fatal("nil indexes unexpectedly succeeded") }
	if _, err := BuildTableLineageGraphRevisionImpact([]*TableLineageGraphIndex{nil, nil}); err == nil {
		t.Fatal("nil index unexpectedly succeeded")
	}
	valid, err := NewTableLineageGraphIndex(TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{{ID: "out", PlanNodeID: "p", Operation: "Source", Column: "out", Terminal: true}},
	})
	if err != nil { t.Fatal(err) }
	if _, err := BuildTableLineageGraphRevisionImpact([]*TableLineageGraphIndex{valid}); err == nil {
		t.Fatal("single revision unexpectedly succeeded")
	}
}

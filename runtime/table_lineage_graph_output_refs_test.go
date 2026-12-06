package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexAffectedOutputsForSharedNode(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "outA", NodeID: "outA"},
			{OutputName: "outB", NodeID: "outB"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "outA", PlanNodeID: "p0", Operation: "Project", Column: "outA"},
			{ID: "outB", PlanNodeID: "p1", Operation: "Project", Column: "outB"},
			{ID: "shared", PlanNodeID: "p2", Operation: "Project", Column: "shared"},
			{ID: "source", PlanNodeID: "p3", Operation: "Source", Column: "source", Terminal: true},
			{ID: "branchA", PlanNodeID: "p4", Operation: "Project", Column: "branchA"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "outA", To: "shared"},
			{From: "outA", To: "branchA"},
			{From: "branchA", To: "shared"},
			{From: "outB", To: "shared"},
			{From: "shared", To: "source"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	if got, want := index.AffectedOutputsForNode("shared"), []string{"outA", "outB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shared node outputs = %#v, want %#v", got, want)
	}
	if got, want := index.AffectedOutputsForNode("source"), []string{"outA", "outB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("shared terminal outputs = %#v, want %#v", got, want)
	}
	updatedNode := graph.Nodes[2]
	updatedNode.Operation = "SharedProjectV2"
	updated, err := index.ApplyChanges(TableLineageGraphChangeSet{UpdatedNodes: []ColumnLineageGraphNode{updatedNode}})
	if err != nil { t.Fatal(err) }
	if got, want := updated.AffectedOutputsForNode("shared"), []string{"outA", "outB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata-updated shared node outputs = %#v, want %#v", got, want)
	}
	if got, want := updated.DependencyMatrix(), updated.Graph().DependencyMatrix(); !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata patch matrix differs from full recomputation: %#v != %#v", got, want)
	}
	if got := index.AffectedOutputsForNode("missing"); len(got) != 0 { t.Fatalf("unknown node outputs = %#v", got) }
	got := index.AffectedOutputsForNode("shared")
	got[0] = "corrupted"
	if want := []string{"outA", "outB"}; !reflect.DeepEqual(index.AffectedOutputsForNode("shared"), want) {
		t.Fatal("caller mutated the output reference index")
	}
}

func TestTableLineageGraphIndexAffectedOutputsForNodeUpdatesWithRootChanges(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "outA", NodeID: "outA"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "outA", PlanNodeID: "p0", Operation: "Project", Column: "outA"},
			{ID: "outB", PlanNodeID: "p1", Operation: "Project", Column: "outB"},
			{ID: "shared", PlanNodeID: "p2", Operation: "Project", Column: "shared"},
			{ID: "source", PlanNodeID: "p3", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "outA", To: "shared"}, {From: "outB", To: "shared"}, {From: "shared", To: "source"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	roots := []TableLineageRoot{{OutputName: "outA", NodeID: "outA"}, {OutputName: "outB", NodeID: "outB"}}
	updated, err := index.ApplyChanges(TableLineageGraphChangeSet{Roots: &roots})
	if err != nil { t.Fatal(err) }
	if got, want := updated.AffectedOutputsForNode("shared"), []string{"outA", "outB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("updated shared node outputs = %#v, want %#v", got, want)
	}
	if got, want := index.AffectedOutputsForNode("shared"), []string{"outA"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("original output references mutated: %#v", got)
	}
}

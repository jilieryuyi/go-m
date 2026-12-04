package runtime

import (
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexApplyChangesRefreshesOnlyRootRows(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "outA", NodeID: "outA"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "outA", PlanNodeID: "p0", Operation: "Project", Column: "outA"},
			{ID: "outB", PlanNodeID: "p1", Operation: "Project", Column: "outB"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "outA", To: "outB"},
			{From: "outB", To: "source"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	original := index.Graph()
	roots := []TableLineageRoot{
		{OutputName: "outA", NodeID: "outA"},
		{OutputName: "outB", NodeID: "outB"},
	}
	withSecondRoot, err := index.ApplyChanges(TableLineageGraphChangeSet{Roots: &roots})
	if err != nil { t.Fatal(err) }
	if got, want := withSecondRoot.DependencyMatrix(), withSecondRoot.Graph().DependencyMatrix(); !reflect.DeepEqual(got, want) {
		t.Fatalf("matrix after adding root differs from full rebuild: %#v != %#v", got, want)
	}
	if len(withSecondRoot.DependencyMatrix()) != 2 { t.Fatalf("matrix rows = %d, want 2", len(withSecondRoot.DependencyMatrix())) }
	if !reflect.DeepEqual(index.Graph(), original) { t.Fatal("root update mutated original index") }
	if err := withSecondRoot.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }

	remaining := []TableLineageRoot{{OutputName: "outA", NodeID: "outA"}}
	withoutSecondRoot, err := withSecondRoot.ApplyChanges(TableLineageGraphChangeSet{Roots: &remaining})
	if err != nil { t.Fatal(err) }
	if got, want := withoutSecondRoot.DependencyMatrix(), withoutSecondRoot.Graph().DependencyMatrix(); !reflect.DeepEqual(got, want) {
		t.Fatalf("matrix after removing root differs from full rebuild: %#v != %#v", got, want)
	}
	if len(withoutSecondRoot.DependencyMatrix()) != 1 || withoutSecondRoot.DependencyMatrix()[0].OutputName != "outA" {
		t.Fatalf("unexpected rows after root removal: %#v", withoutSecondRoot.DependencyMatrix())
	}
	if len(withSecondRoot.DependencyMatrix()) != 2 { t.Fatal("root removal mutated prior index") }
}

func TestTableLineageGraphIndexApplyChangesRootRedirectRefreshesRow(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "sourceA", PlanNodeID: "p1", Operation: "Source", Column: "sourceA", Terminal: true},
			{ID: "sourceB", PlanNodeID: "p2", Operation: "Source", Column: "sourceB", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "sourceA"}, {From: "out", To: "sourceB"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	// A root's node identity must match its output column. Redirect to another
	// node with the same column by replacing the root vertex in a valid graph.
	redirected := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out2"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out2", PlanNodeID: "p3", Operation: "Project", Column: "out"},
			{ID: "sourceB", PlanNodeID: "p2", Operation: "Source", Column: "sourceB", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out2", To: "sourceB"}},
	}
	updated, err := index.ApplyGraphSnapshot(redirected)
	if err != nil { t.Fatal(err) }
	if got, want := updated.DependencyMatrix(), redirected.DependencyMatrix(); !reflect.DeepEqual(got, want) {
		t.Fatalf("redirected root matrix differs from full rebuild: %#v != %#v", got, want)
	}
}

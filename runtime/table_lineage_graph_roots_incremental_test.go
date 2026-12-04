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
		Roots: []TableLineageRoot{
			{OutputName: "out", NodeID: "out1"},
			{OutputName: "other", NodeID: "other"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out1", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "out2", PlanNodeID: "p1", Operation: "Project", Column: "out"},
			{ID: "other", PlanNodeID: "p2", Operation: "Project", Column: "other"},
			{ID: "source", PlanNodeID: "p3", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "other", To: "out1"},
			{From: "out1", To: "out2"},
			{From: "out2", To: "source"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	roots := []TableLineageRoot{
		{OutputName: "out", NodeID: "out2"},
		{OutputName: "other", NodeID: "other"},
	}
	updated, err := index.ApplyChanges(TableLineageGraphChangeSet{Roots: &roots})
	if err != nil { t.Fatal(err) }
	if got, want := updated.DependencyMatrix(), updated.Graph().DependencyMatrix(); !reflect.DeepEqual(got, want) {
		t.Fatalf("redirected root matrix differs from full rebuild: %#v != %#v", got, want)
	}
	if got := index.Graph().Roots[0].NodeID; got != "out1" { t.Fatalf("original root was mutated: %q", got) }
}

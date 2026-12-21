package runtime

import (
	"reflect"
	"testing"
)

func TestDependencyMatrixCarriesNestedSourcePathsAcrossEdges(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p2", Operation: "Project", Column: "result"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Expand", Column: "payload"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "payload", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "middle", SourceInputIndex: 0, SourcePath: []string{"record"}},
			{From: "middle", To: "source", SourceInputIndex: 0, SourcePath: []string{"nested", "value"}},
		},
	}
	if err := graph.Validate(); err != nil { t.Fatalf("validate graph: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 1 || len(matrix[0].SourceReferences) != 1 {
		t.Fatalf("dependency matrix = %#v", matrix)
	}
	want := []string{"record", "nested", "value"}
	if !reflect.DeepEqual(matrix[0].SourceReferences[0].Path, want) {
		t.Fatalf("source path = %#v, want %#v", matrix[0].SourceReferences[0].Path, want)
	}
}

func TestDependencyMatrixKeepsDistinctRoutesButDeduplicatesEquivalentSourcePaths(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p2", Operation: "Project", Column: "result"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Expand", Column: "payload"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "payload", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "middle", SourceInputIndex: 0, SourcePath: []string{"record"}},
			{From: "out", To: "middle", SourceInputIndex: 1, SourcePath: []string{"record"}},
			{From: "out", To: "middle", SourceInputIndex: 2, SourcePath: []string{"alternate"}},
			{From: "middle", To: "source", SourceInputIndex: 0, SourcePath: []string{"value"}},
		},
	}
	if err := graph.Validate(); err != nil { t.Fatalf("validate graph: %v", err) }
	matrix := graph.DependencyMatrix()
	if len(matrix) != 1 || len(matrix[0].SourceReferences) != 2 {
		t.Fatalf("source references = %#v, want two distinct nested paths", matrix)
	}
	want := [][]string{{"record", "value"}, {"alternate", "value"}}
	for i := range want {
		if !reflect.DeepEqual(matrix[0].SourceReferences[i].Path, want[i]) {
			t.Fatalf("source reference %d path = %#v, want %#v", i, matrix[0].SourceReferences[i].Path, want[i])
		}
	}
	if !reflect.DeepEqual(matrix[0].SourceColumns, []string{"payload"}) {
		t.Fatalf("legacy source columns = %#v, want one de-duplicated column", matrix[0].SourceColumns)
	}
}

func TestDependencyMatrixUsesTerminalNodePathAsFallback(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "payload", NodeID: "source"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "payload", Terminal: true, SourcePath: []string{"record", "value"}},
		},
	}
	matrix := graph.DependencyMatrix()
	if len(matrix) != 1 || len(matrix[0].SourceReferences) != 1 ||
		!reflect.DeepEqual(matrix[0].SourceReferences[0].Path, []string{"record", "value"}) {
		t.Fatalf("terminal node path fallback lost: %#v", matrix)
	}
}

func TestLineageGraphDiffDetectsNestedPathChangesFromEdges(t *testing.T) {
	makeGraph := func(path []string) TableLineageGraph {
		return TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
			Nodes: []ColumnLineageGraphNode{
				{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "result"},
				{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "payload", Terminal: true},
			},
			Edges: []ColumnLineageGraphEdge{{From: "out", To: "source", SourceInputIndex: 0, SourcePath: path}},
		}
	}
	diff, err := DiffTableLineageGraphs(makeGraph([]string{"record", "old"}), makeGraph([]string{"record", "new"}))
	if err != nil { t.Fatalf("diff graphs: %v", err) }
	if len(diff.OutputChanges) != 1 { t.Fatalf("output changes = %#v", diff.OutputChanges) }
	change := diff.OutputChanges[0]
	if change.ChangeKind != "changed" || len(change.AddedSources) != 1 || len(change.RemovedSources) != 1 {
		t.Fatalf("nested path change = %#v", change)
	}
	if !reflect.DeepEqual(change.AddedSources[0].Path, []string{"record", "new"}) ||
		!reflect.DeepEqual(change.RemovedSources[0].Path, []string{"record", "old"}) {
		t.Fatalf("diff lost edge-level source paths: %#v", change)
	}
}

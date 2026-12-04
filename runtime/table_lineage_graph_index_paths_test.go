package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func TestIndexedTraceColumnImpactPathsEnumeratesDistinctRoutes(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p2", Operation: "Join", Column: "result"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left_value"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right_value"},
			{ID: "source", PlanNodeID: "source-plan", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "left", SourceInputIndex: 0, SourcePath: []string{"left_record"}},
			{From: "out", To: "right", SourceInputIndex: 1, SourcePath: []string{"right_record"}},
			{From: "left", To: "source", SourceInputIndex: 0, SourcePath: []string{"value"}},
			{From: "right", To: "source", SourceInputIndex: 0, SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "source-plan", SourceName: "value",
	})
	if err != nil { t.Fatalf("trace all paths: %v", err) }
	if len(got) != 2 { t.Fatalf("got %d paths, want 2: %#v", len(got), got) }
	wantInput := [][]int{{0, 0}, {1, 0}}
	wantSource := [][]string{{"left_record", "value"}, {"right_record", "value"}}
	for n := range got {
		if !reflect.DeepEqual(got[n].InputPath, wantInput[n]) ||
			!reflect.DeepEqual(got[n].SourcePath, wantSource[n]) {
			t.Fatalf("path %d = %#v, want input %v and source %v", n, got[n], wantInput[n], wantSource[n])
		}
		if len(got[n].Path) != 3 || len(got[n].EdgePath) != 2 {
			t.Fatalf("path %d has incomplete graph trace: %#v", n, got[n])
		}
	}
}

func TestIndexedTraceColumnImpactPathsAppliesExactRouteFilters(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p2", Operation: "Join", Column: "result"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left_value"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right_value"},
			{ID: "source", PlanNodeID: "source-plan", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "left", SourceInputIndex: 0, SourcePath: []string{"left_record"}},
			{From: "out", To: "right", SourceInputIndex: 1, SourcePath: []string{"right_record"}},
			{From: "left", To: "source", SourceInputIndex: 0, SourcePath: []string{"value"}},
			{From: "right", To: "source", SourceInputIndex: 0, SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "source-plan", SourceName: "value",
		InputPath: []int{1, 0}, SourcePath: []string{"right_record", "value"},
	})
	if err != nil { t.Fatalf("trace filtered path: %v", err) }
	if len(got) != 1 || !reflect.DeepEqual(got[0].InputPath, []int{1, 0}) {
		t.Fatalf("filtered paths = %#v", got)
	}
	if _, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "source-plan", SourceName: "value", InputPath: []int{-1},
	}); err == nil { t.Fatal("expected negative input index to fail") }
	if _, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "source-plan", SourceName: "value", MaxPaths: 1,
	}); err == nil { t.Fatal("expected path limit to fail") }
}

func TestIndexedTraceColumnImpactPathsReturnsDetachedSnapshots(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p1", Operation: "Project", Column: "result"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{
			From: "out", To: "source", SourceInputIndex: 0, SourcePath: []string{"record", "value"},
		}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "p0", SourceName: "value",
	})
	if err != nil { t.Fatalf("trace path: %v", err) }
	if len(got) != 1 { t.Fatalf("got %d paths, want 1", len(got)) }
	got[0].SourcePath[0] = "mutated"
	got[0].Path[0].ID = "mutated"
	got[0].Path[0].SourcePath = []string{"mutated"}
	got[0].EdgePath[0].SourcePath[0] = "mutated"
	fresh, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "p0", SourceName: "value",
	})
	if err != nil { t.Fatalf("trace fresh path: %v", err) }
	if len(fresh) != 1 || !reflect.DeepEqual(fresh[0].SourcePath, []string{"record", "value"}) ||
		fresh[0].Path[0].ID != "out" ||
		!reflect.DeepEqual(fresh[0].EdgePath[0].SourcePath, []string{"record", "value"}) {
		t.Fatalf("returned path mutated index state: %#v", fresh)
	}
}

func TestIndexedTraceColumnImpactPathsValidatesQueryAndNilIndex(t *testing.T) {
	var nilIndex *TableLineageGraphIndex
	if _, err := nilIndex.TraceColumnImpactPaths(TableColumnImpactQuery{}); err == nil {
		t.Fatal("expected nil index to fail")
	}
	index, err := NewTableLineageGraphIndex(TableLineageGraph{})
	if err != nil { t.Fatalf("create empty index: %v", err) }
	if _, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{SourceName: "value"}); err == nil {
		t.Fatal("expected empty plan node ID to fail")
	}
	if _, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{PlanNodeID: "p0"}); err == nil {
		t.Fatal("expected empty source name to fail")
	}
}

func makeLineageImpactChainGraph(size int) TableLineageGraph {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "node-0"}},
		Nodes: make([]ColumnLineageGraphNode, size),
		Edges: make([]ColumnLineageGraphEdge, 0, size-1),
	}
	for n := 0; n < size; n++ {
		node := ColumnLineageGraphNode{
			ID: fmt.Sprintf("node-%d", n),
			PlanNodeID: "transform",
			Operation: "Project",
			Column: "value",
		}
		if n == size-1 {
			node.PlanNodeID = "source-plan"
			node.Operation = "Source"
			node.Terminal = true
		}
		graph.Nodes[n] = node
		if n > 0 {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: fmt.Sprintf("node-%d", n-1),
				To: node.ID,
				SourceInputIndex: 0,
			})
		}
	}
	return graph
}

func TestIndexedTraceColumnImpactPathsHandlesDeepGraphs(t *testing.T) {
	const depth = 12000
	index, err := NewTableLineageGraphIndex(makeLineageImpactChainGraph(depth))
	if err != nil {
		t.Fatalf("create deep graph index: %v", err)
	}
	got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
		PlanNodeID: "source-plan",
		SourceName: "value",
	})
	if err != nil {
		t.Fatalf("trace deep graph: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d paths, want 1", len(got))
	}
	if len(got[0].Path) != depth || len(got[0].EdgePath) != depth-1 {
		t.Fatalf("deep path lengths = nodes:%d edges:%d, want %d and %d",
			len(got[0].Path), len(got[0].EdgePath), depth, depth-1)
	}
	if got[0].Path[0].ID != "node-0" || got[0].Path[depth-1].PlanNodeID != "source-plan" {
		t.Fatalf("deep path endpoints are incorrect: first=%#v last=%#v",
			got[0].Path[0], got[0].Path[depth-1])
	}
}

func BenchmarkIndexedTraceColumnImpactPaths(b *testing.B) {
	index, err := NewTableLineageGraphIndex(makeLineageImpactChainGraph(256))
	if err != nil {
		b.Fatalf("create benchmark graph index: %v", err)
	}
	query := TableColumnImpactQuery{PlanNodeID: "source-plan", SourceName: "value"}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.TraceColumnImpactPaths(query); err != nil {
			b.Fatal(err)
		}
	}
}

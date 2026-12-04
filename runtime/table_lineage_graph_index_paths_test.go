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

func TestTableLineageGraphIndexPositionBackedQueriesMatchReference(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p2", Operation: "Join", Column: "result"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right"},
			{ID: "shared", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
			{ID: "isolated", PlanNodeID: "p0", Operation: "Source", Column: "unused", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "left", SourceInputIndex: 0},
			{From: "out", To: "right", SourceInputIndex: 1},
			{From: "left", To: "shared", SourceInputIndex: 0},
			{From: "right", To: "shared", SourceInputIndex: 0},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	for _, start := range []string{"out", "left", "right", "shared", "isolated", "missing"} {
		if got, want := nodeIDs(index.Upstream(start)), nodeIDs(graph.Upstream(start)); !reflect.DeepEqual(got, want) {
			t.Fatalf("index upstream(%q) = %v, want %v", start, got, want)
		}
		if got, want := nodeIDs(index.Downstream(start)), nodeIDs(graph.Downstream(start)); !reflect.DeepEqual(got, want) {
			t.Fatalf("index downstream(%q) = %v, want %v", start, got, want)
		}
	}
	for _, pair := range [][2]string{{"out", "shared"}, {"out", "right"}, {"left", "right"}, {"shared", "out"}, {"isolated", "isolated"}} {
		got, gotOK := index.FindPath(pair[0], pair[1])
		want, wantOK := graph.FindPath(pair[0], pair[1])
		if gotOK != wantOK || !reflect.DeepEqual(nodeIDs(got), nodeIDs(want)) {
			t.Fatalf("index path %q -> %q = %v, %v; want %v, %v",
				pair[0], pair[1], nodeIDs(got), gotOK, nodeIDs(want), wantOK)
		}
	}
}

func nodeIDs(nodes []ColumnLineageGraphNode) []string {
	ids := make([]string, len(nodes))
	for n, node := range nodes {
		ids[n] = node.ID
	}
	return ids
}

func BenchmarkTableLineageGraphIndexQueries(b *testing.B) {
	graph := makeLineageImpactChainGraph(256)
	graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: "middle", NodeID: "node-128"})
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatalf("create index: %v", err)
	}
	sources := []TableColumnDependencySource{
		{PlanNodeID: "source-plan", ColumnName: "value"},
		{PlanNodeID: "missing-plan", ColumnName: "missing"},
	}
	b.Run("upstream", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			_ = index.Upstream("node-0")
		}
	})
	b.Run("downstream", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			_ = index.Downstream("node-255")
		}
	})
	b.Run("shortest-path", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			_, _ = index.FindPath("node-0", "node-255")
		}
	})
	b.Run("batch-impact", func(b *testing.B) {
		b.ReportAllocs()
		for n := 0; n < b.N; n++ {
			_, _ = index.OutputsDependingOnSources(sources)
		}
	})
}

func TestTableLineageGraphIndexBatchImpactPropagatesAcrossSharedRoots(t *testing.T) {
	const rootCount = 70 // Crosses a uint64 membership-word boundary.
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+4),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount*2+2),
	}
	for n := 0; n < rootCount; n++ {
		rootID := fmt.Sprintf("root-%02d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: fmt.Sprintf("output-%02d", n), NodeID: rootID}
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: rootID, PlanNodeID: "projection", Operation: "Project", Column: "value",
		})
		graph.Edges = append(graph.Edges,
			ColumnLineageGraphEdge{From: rootID, To: "shared-a", SourceInputIndex: 0},
			ColumnLineageGraphEdge{From: rootID, To: "shared-b", SourceInputIndex: 1},
		)
	}
	graph.Nodes = append(graph.Nodes,
		ColumnLineageGraphNode{ID: "shared-a", PlanNodeID: "join", Operation: "Join", Column: "a"},
		ColumnLineageGraphNode{ID: "shared-b", PlanNodeID: "join", Operation: "Join", Column: "b"},
		ColumnLineageGraphNode{ID: "source-a", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		ColumnLineageGraphNode{ID: "source-b", PlanNodeID: "source", Operation: "Source", Column: "other", Terminal: true},
	)
	graph.Edges = append(graph.Edges,
		ColumnLineageGraphEdge{From: "shared-a", To: "source-a", SourceInputIndex: 0},
		ColumnLineageGraphEdge{From: "shared-b", To: "source-a", SourceInputIndex: 0},
		ColumnLineageGraphEdge{From: "shared-b", To: "source-b", SourceInputIndex: 1},
	)
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create multi-root index: %v", err)
	}
	sources := []TableColumnDependencySource{
		{PlanNodeID: "source", ColumnName: "other"},
		{PlanNodeID: "source", ColumnName: "value"},
		{PlanNodeID: "absent", ColumnName: "missing"},
		{PlanNodeID: "source", ColumnName: "other"},
	}
	got, err := index.OutputsDependingOnSources(sources)
	if err != nil {
		t.Fatalf("batch impact: %v", err)
	}
	want := make([]TableLineageSourceImpact, 3)
	want[0] = TableLineageSourceImpact{PlanNodeID: "source", ColumnName: "other", OutputNames: make([]string, rootCount)}
	want[1] = TableLineageSourceImpact{PlanNodeID: "source", ColumnName: "value", OutputNames: make([]string, rootCount)}
	want[2] = TableLineageSourceImpact{PlanNodeID: "absent", ColumnName: "missing", OutputNames: []string{}}
	for n := 0; n < rootCount; n++ {
		name := fmt.Sprintf("output-%02d", n)
		want[0].OutputNames[n] = name
		want[1].OutputNames[n] = name
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("batch impacts = %#v, want %#v", got, want)
	}
}

func BenchmarkTableLineageGraphIndexBatchImpactSharedRoots(b *testing.B) {
	const rootCount = 512
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+130),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount*2+130),
	}
	for n := 0; n < rootCount; n++ {
		rootID := fmt.Sprintf("root-%04d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: rootID, NodeID: rootID}
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: rootID, PlanNodeID: "p", Operation: "Project", Column: "value"})
		graph.Edges = append(graph.Edges,
			ColumnLineageGraphEdge{From: rootID, To: "shared-0", SourceInputIndex: 0},
			ColumnLineageGraphEdge{From: rootID, To: "shared-1", SourceInputIndex: 1},
		)
	}
	for n := 0; n < 128; n++ {
		id := fmt.Sprintf("shared-%d", n)
		node := ColumnLineageGraphNode{ID: id, PlanNodeID: "transform", Operation: "Project", Column: "value"}
		if n == 127 {
			node.PlanNodeID = "source-plan"
			node.Operation = "Source"
			node.Terminal = true
		}
		graph.Nodes = append(graph.Nodes, node)
		if n > 0 {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmt.Sprintf("shared-%d", n-1), To: id})
		}
	}
	graph.Edges = append(graph.Edges,
		ColumnLineageGraphEdge{From: "shared-0", To: "shared-2"},
	)
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatalf("create shared-root graph index: %v", err)
	}
	sources := []TableColumnDependencySource{{PlanNodeID: "source-plan", ColumnName: "value"}}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.OutputsDependingOnSources(sources); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTableLineageGraphIndexSourcesDependingOnOutputs(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "first", NodeID: "out-a"},
			{OutputName: "second", NodeID: "out-b"},
			{OutputName: "empty", NodeID: "out-empty"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out-a", PlanNodeID: "p3", Operation: "Project", Column: "a"},
			{ID: "out-b", PlanNodeID: "p3", Operation: "Project", Column: "b"},
			{ID: "out-empty", PlanNodeID: "p3", Operation: "Project", Column: "empty"},
			{ID: "shared", PlanNodeID: "p2", Operation: "Join", Column: "joined"},
			{ID: "source-x", PlanNodeID: "p1", Operation: "Source", Column: "value", SourcePath: []string{"record", "x"}, Terminal: true},
			{ID: "source-y", PlanNodeID: "p0", Operation: "Source", Column: "value", SourcePath: []string{"record", "y"}, Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out-a", To: "shared", SourceInputIndex: 0},
			{From: "out-b", To: "shared", SourceInputIndex: 0},
			{From: "shared", To: "source-x", SourceInputIndex: 0},
			{From: "shared", To: "source-y", SourceInputIndex: 1},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.SourcesDependingOnOutputs([]string{"second", "first", "second", "empty"})
	if err != nil { t.Fatalf("query output sources: %v", err) }
	if len(got) != 3 { t.Fatalf("got %d output results, want 3", len(got)) }
	wantSources := []TableColumnDependencySource{
		{NodeID: "source-x", PlanNodeID: "p1", Operation: "Source", ColumnName: "value", Path: []string{"record", "x"}},
		{NodeID: "source-y", PlanNodeID: "p0", Operation: "Source", ColumnName: "value", Path: []string{"record", "y"}},
	}
	if got[0].OutputName != "second" || !reflect.DeepEqual(got[0].Sources, wantSources) {
		t.Fatalf("second sources = %#v", got[0])
	}
	if got[1].OutputName != "first" || !reflect.DeepEqual(got[1].Sources, wantSources) {
		t.Fatalf("first sources = %#v", got[1])
	}
	if got[2].OutputName != "empty" || len(got[2].Sources) != 0 {
		t.Fatalf("empty output sources = %#v", got[2])
	}
	got[0].Sources[0].Path[0] = "mutated"
	again, err := index.SourcesDependingOnOutputs([]string{"second"})
	if err != nil { t.Fatalf("repeat query: %v", err) }
	if again[0].Sources[0].Path[0] != "record" {
		t.Fatalf("query result path aliases index storage: %#v", again[0].Sources[0].Path)
	}
}

func TestTableLineageGraphIndexSourcesDependingOnOutputsValidation(t *testing.T) {
	var nilIndex *TableLineageGraphIndex
	if _, err := nilIndex.SourcesDependingOnOutputs(nil); err == nil {
		t.Fatal("expected nil-index error")
	}
	index, err := NewTableLineageGraphIndex(TableLineageGraph{})
	if err != nil { t.Fatalf("create empty index: %v", err) }
	if got, err := index.SourcesDependingOnOutputs(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty selector query = %#v, %v", got, err)
	}
	if _, err := index.SourcesDependingOnOutputs([]string{""}); err == nil {
		t.Fatal("expected empty output-name error")
	}
	if _, err := index.SourcesDependingOnOutputs([]string{"missing"}); err == nil {
		t.Fatal("expected unknown output error")
	}
}

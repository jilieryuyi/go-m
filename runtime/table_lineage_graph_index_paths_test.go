package runtime

import (
	"fmt"
	"math/rand"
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

func TestTableLineageGraphIndexRandomDAGQueriesMatchReference(t *testing.T) {
	rng := rand.New(rand.NewSource(501))
	for trial := 0; trial < 40; trial++ {
		const rootCount = 8
		const nodeCount = 42
		graph := TableLineageGraph{
			Roots: make([]TableLineageRoot, rootCount),
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for n := 0; n < nodeCount; n++ {
			node := ColumnLineageGraphNode{
				ID: fmt.Sprintf("trial-%02d-node-%02d", trial, n),
				PlanNodeID: fmt.Sprintf("plan-%02d", n%7),
				Operation: "Transform",
				Column: fmt.Sprintf("column-%02d", n%5),
				SourcePath: []string{fmt.Sprintf("field-%d", n%3)},
			}
			if n >= 27 && n < 37 {
				node.Terminal = true
				node.Operation = "Source"
			}
			graph.Nodes[n] = node
			if n < rootCount {
				graph.Roots[n] = TableLineageRoot{OutputName: fmt.Sprintf("output-%02d", n), NodeID: node.ID}
			}
		}
		// Edges always point to a larger node index, making the generated
		// graph acyclic while allowing sparse, dense, and shared subgraphs.
		for from := 0; from < nodeCount-1; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(100) < 13 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: graph.Nodes[from].ID,
						To: graph.Nodes[to].ID,
						SourceInputIndex: rng.Intn(3),
					})
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatalf("trial %d: build index: %v", trial, err) }

		type exactKey struct { planNodeID, columnName string }
		selectorsByKey := make(map[exactKey]struct{})
		selectors := make([]TableColumnDependencySource, 0)
		for _, node := range graph.Nodes {
			if !node.Terminal { continue }
			key := exactKey{node.PlanNodeID, node.Column}
			if _, exists := selectorsByKey[key]; exists { continue }
			selectorsByKey[key] = struct{}{}
			selectors = append(selectors, TableColumnDependencySource{PlanNodeID: key.planNodeID, ColumnName: key.columnName})
		}
		gotBatch, err := index.OutputsDependingOnSources(selectors)
		if err != nil { t.Fatalf("trial %d: batch query: %v", trial, err) }
		wantBatch := make([]TableLineageSourceImpact, len(selectors))
		for n, selector := range selectors {
			wantBatch[n] = TableLineageSourceImpact{PlanNodeID: selector.PlanNodeID, ColumnName: selector.ColumnName, OutputNames: []string{}}
			for _, root := range graph.Roots {
				visited := make(map[string]bool)
				queue := []string{root.NodeID}
				visited[root.NodeID] = true
				for head := 0; head < len(queue); head++ {
					for _, edge := range graph.Edges {
						if edge.From != queue[head] || visited[edge.To] { continue }
						visited[edge.To] = true
						queue = append(queue, edge.To)
					}
				}
				for _, node := range graph.Nodes {
					if visited[node.ID] && node.Terminal && node.PlanNodeID == selector.PlanNodeID && node.Column == selector.ColumnName {
						wantBatch[n].OutputNames = append(wantBatch[n].OutputNames, root.OutputName)
					}
				}
			}
		}
		if !reflect.DeepEqual(gotBatch, wantBatch) {
			t.Fatalf("trial %d: batch query mismatch\ngot:  %#v\nwant: %#v", trial, gotBatch, wantBatch)
		}

		outputNames := make([]string, 0, rootCount)
		for n := rootCount-1; n >= 0; n-- { outputNames = append(outputNames, graph.Roots[n].OutputName) }
		gotReverse, err := index.SourcesDependingOnOutputs(outputNames)
		if err != nil { t.Fatalf("trial %d: reverse query: %v", trial, err) }
		if len(gotReverse) != len(outputNames) { t.Fatalf("trial %d: reverse result count %d, want %d", trial, len(gotReverse), len(outputNames)) }
		for n, outputName := range outputNames {
			rootIndex := rootCount-1-n
			visited := make(map[string]bool)
			queue := []string{graph.Roots[rootIndex].NodeID}
			visited[queue[0]] = true
			for head := 0; head < len(queue); head++ {
				for _, edge := range graph.Edges {
					if edge.From != queue[head] || visited[edge.To] { continue }
					visited[edge.To] = true
					queue = append(queue, edge.To)
				}
			}
			wantSources := make([]TableColumnDependencySource, 0)
			seenSources := make(map[string]bool)
			for _, node := range graph.Nodes {
				if !visited[node.ID] || !node.Terminal { continue }
				key := fmt.Sprintf("%s\\x00%s\\x00%q", node.PlanNodeID, node.Column, node.SourcePath)
				if seenSources[key] { continue }
				seenSources[key] = true
				wantSources = append(wantSources, TableColumnDependencySource{
					NodeID: node.ID, PlanNodeID: node.PlanNodeID, Operation: node.Operation,
					ColumnName: node.Column, Path: append([]string(nil), node.SourcePath...),
				})
			}
			if gotReverse[n].OutputName != outputName || !reflect.DeepEqual(gotReverse[n].Sources, wantSources) {
				t.Fatalf("trial %d output %q reverse mismatch\ngot:  %#v\nwant: %#v", trial, outputName, gotReverse[n], TableLineageOutputSources{OutputName: outputName, Sources: wantSources})
			}
		}
	}
}

func BenchmarkTableLineageGraphIndexReverseSourcesSharedRoots(b *testing.B) {
	const rootCount = 512
	const terminalCount = 96
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+terminalCount+32),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount*2+terminalCount+32),
	}
	for n := 0; n < rootCount; n++ {
		id := fmt.Sprintf("reverse-root-%04d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: id, NodeID: id}
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: "output-plan", Operation: "Project", Column: "value"})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: id, To: "reverse-shared-0"})
	}
	for n := 0; n < 32; n++ {
		id := fmt.Sprintf("reverse-shared-%d", n)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: "transform-plan", Operation: "Transform", Column: "value"})
		if n > 0 {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmt.Sprintf("reverse-shared-%d", n-1), To: id})
		}
	}
	for n := 0; n < terminalCount; n++ {
		id := fmt.Sprintf("reverse-terminal-%03d", n)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: fmt.Sprintf("source-plan-%03d", n), Operation: "Source",
			Column: fmt.Sprintf("field-%03d", n), Terminal: true,
		})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: "reverse-shared-31", To: id})
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { b.Fatalf("create reverse shared-root index: %v", err) }
	outputs := make([]string, rootCount)
	for n := range outputs { outputs[n] = graph.Roots[n].OutputName }
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.SourcesDependingOnOutputs(outputs); err != nil { b.Fatal(err) }
	}
}

func TestTableLineageGraphIndexReverseSourcesAccumulatesEdgePaths(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "result", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p-out", Operation: "Project", Column: "result"},
			{ID: "left", PlanNodeID: "p-left", Operation: "Transform", Column: "value"},
			{ID: "right", PlanNodeID: "p-right", Operation: "Transform", Column: "value"},
			{ID: "source", PlanNodeID: "p-source", Operation: "Source", Column: "value", SourcePath: []string{"fallback"}, Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "left", SourcePath: []string{"record", "left"}},
			{From: "out", To: "right", SourcePath: []string{"record", "right"}},
			{From: "left", To: "source", SourcePath: []string{"value"}},
			{From: "right", To: "source", SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.SourcesDependingOnOutputs([]string{"result"})
	if err != nil { t.Fatalf("reverse query: %v", err) }
	want := []TableColumnDependencySource{
		{NodeID: "source", PlanNodeID: "p-source", Operation: "Source", ColumnName: "value", Path: []string{"record", "left", "value"}},
		{NodeID: "source", PlanNodeID: "p-source", Operation: "Source", ColumnName: "value", Path: []string{"record", "right", "value"}},
	}
	if len(got) != 1 || !reflect.DeepEqual(got[0].Sources, want) {
		t.Fatalf("reverse sources = %#v, want %#v", got, want)
	}
	matrix := graph.DependencyMatrix()
	if len(matrix) != 1 || !reflect.DeepEqual(matrix[0].SourceReferences, want) {
		t.Fatalf("dependency matrix sources = %#v, want %#v", matrix, want)
	}
}

func TestLineageSourcePathKeyIsUnambiguous(t *testing.T) {
	if lineageSourcePathKey([]string{"ab", "c"}) == lineageSourcePathKey([]string{"a", "bc"}) {
		t.Fatal("path key collides for different segment boundaries")
	}
	if lineageSourcePathKey(nil) != lineageSourcePathKey([]string{}) {
		t.Fatal("nil and empty paths should have the same identity")
	}
}

func BenchmarkTableLineageGraphIndexReverseSourcesPathAwareSharedRoots(b *testing.B) {
	const rootCount = 256
	const branchCount = 16
	const terminalCount = 64
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+branchCount+terminalCount),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount*branchCount+branchCount*terminalCount),
	}
	for n := 0; n < rootCount; n++ {
		id := fmt.Sprintf("path-root-%03d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: id, NodeID: id}
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: "output", Operation: "Project", Column: "value"})
		for branch := 0; branch < branchCount; branch++ {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: id, To: fmt.Sprintf("path-branch-%02d", branch),
				SourcePath: []string{fmt.Sprintf("output-%d", n), fmt.Sprintf("branch-%d", branch)},
			})
		}
	}
	for branch := 0; branch < branchCount; branch++ {
		id := fmt.Sprintf("path-branch-%02d", branch)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: "transform", Operation: "Transform", Column: "value"})
		for source := 0; source < terminalCount; source++ {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: id, To: fmt.Sprintf("path-source-%02d", source),
				SourcePath: []string{fmt.Sprintf("source-%d", source)},
			})
		}
	}
	for source := 0; source < terminalCount; source++ {
		id := fmt.Sprintf("path-source-%02d", source)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: id, PlanNodeID: fmt.Sprintf("source-plan-%02d", source),
			Operation: "Source", Column: "value", Terminal: true,
		})
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { b.Fatalf("create path-aware index: %v", err) }
	outputs := make([]string, rootCount)
	for n := range outputs { outputs[n] = graph.Roots[n].OutputName }
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.SourcesDependingOnOutputs(outputs); err != nil { b.Fatal(err) }
	}
}

func TestTableLineageGraphIndexReverseSourcesPreservesGraphNodeOrder(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p-root", Operation: "Project", Column: "out"},
			{ID: "source-z", PlanNodeID: "p-z", Operation: "Source", Column: "z", Terminal: true},
			{ID: "source-a", PlanNodeID: "p-a", Operation: "Source", Column: "a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "source-a"},
			{From: "root", To: "source-z"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create index: %v", err) }
	got, err := index.SourcesDependingOnOutputs([]string{"out"})
	if err != nil { t.Fatalf("reverse query: %v", err) }
	if len(got) != 1 || len(got[0].Sources) != 2 {
		t.Fatalf("reverse query result = %#v", got)
	}
	if got[0].Sources[0].NodeID != "source-z" || got[0].Sources[1].NodeID != "source-a" {
		t.Fatalf("source order = [%s, %s], want graph node order [source-z, source-a]", got[0].Sources[0].NodeID, got[0].Sources[1].NodeID)
	}
}

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestColumnLineageGraphTraversalAndPath(t *testing.T) {
	g:=ColumnLineageGraph{
		OutputName:"total",
		Nodes:[]ColumnLineageGraphNode{
			{ID:"out",PlanNodeID:"n0",Operation:"Group",Column:"total"},
			{ID:"join",PlanNodeID:"n0.0",Operation:"Join",Column:"amount"},
			{ID:"source",PlanNodeID:"n0.0.0",Operation:"Source",Column:"amount",Terminal:true},
			{ID:"other",PlanNodeID:"n0.0.1",Operation:"Source",Column:"tax",Terminal:true},
		},
		Edges:[]ColumnLineageGraphEdge{{From:"out",To:"join"},{From:"join",To:"source"},{From:"join",To:"other"}},
	}
	if err:=g.Validate(); err!=nil { t.Fatal(err) }
	if got:=g.Upstream("out"); len(got)!=3 { t.Fatalf("upstream count=%d",len(got)) }
	if got:=g.Downstream("source"); len(got)!=2 || got[0].ID!="out" || got[1].ID!="join" { t.Fatalf("downstream=%#v",got) }
	path,ok:=g.FindPath("out","source")
	if !ok || len(path)!=3 || path[0].ID!="out" || path[2].ID!="source" { t.Fatalf("path=%#v found=%v",path,ok) }
	if _,ok:=g.FindPath("source","out"); ok { t.Fatal("reverse path should not exist") }
}

func TestColumnLineageGraphRejectsCycles(t *testing.T) {
	g := ColumnLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "a", PlanNodeID: "n0", Column: "a"},
			{ID: "b", PlanNodeID: "n0.0", Column: "b"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "a", To: "b"},
			{From: "b", To: "a"},
		},
	}
	if err := g.Validate(); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle validation error, got %v", err)
	}
}

func TestColumnLineageGraphJSONRoundTripAndValidation(t *testing.T) {
	g:=ColumnLineageGraph{OutputName:"x",Nodes:[]ColumnLineageGraphNode{{ID:"a",PlanNodeID:"n0",Column:"x",Terminal:true}}}
	data,err:=json.Marshal(g); if err!=nil { t.Fatal(err) }
	var decoded ColumnLineageGraph
	if err:=json.Unmarshal(data,&decoded); err!=nil { t.Fatal(err) }
	if decoded.OutputName!="x" || len(decoded.Nodes)!=1 || decoded.Nodes[0].ID!="a" { t.Fatalf("round trip=%#v",decoded) }
	bad:=[]byte(`{"outputName":"x","nodes":[{"id":"a","planNodeId":"n0","column":"x"}],"edges":[{"from":"a","to":"missing"}]}`)
	if err:=json.Unmarshal(bad,&decoded); err==nil || !strings.Contains(err.Error(),"unknown target") { t.Fatalf("expected invalid edge error, got %v",err) }
}

func TestTraceColumnLineageGraphResourceLimits(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "amount"}}, nil)
	if err != nil { t.Fatal(err) }
	firstValue, err := tableSelectColumns([]Value{TableValue(source), ListValue(TextValue("amount"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	first, _ := firstValue.Table()
	secondValue, err := tableSelectColumns([]Value{TableValue(first), ListValue(TextValue("amount"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, _ := secondValue.Table()
	if _, err := second.TraceColumnLineageGraphWithOptions("amount", LineageTraceOptions{MaxDepth: 1, MaxNodes: 10}); err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("expected depth limit error, got %v", err)
	}
	if _, err := second.TraceColumnLineageGraphWithOptions("amount", LineageTraceOptions{MaxDepth: 10, MaxNodes: 1}); err == nil || !strings.Contains(err.Error(), "maximum node count") {
		t.Fatalf("expected node limit error, got %v", err)
	}
	if _, err := second.TraceColumnLineageGraphWithOptions("amount", LineageTraceOptions{}); err == nil {
		t.Fatal("expected invalid zero limits")
	}
}

func TestTraceAffectedColumnsByMultipleSources(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "amount"}, {Name: "label"}}, nil)
	if err != nil { t.Fatal(err) }
	value, err := tableSelectColumns([]Value{TableValue(source), ListValue(TextValue("amount"), TextValue("id"))}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	projected, _ := value.Table()
	affected, err := projected.TraceAffectedColumnsBySources([]string{"id", "amount", "id"})
	if err != nil { t.Fatal(err) }
	if len(affected) != 2 || affected[0] != "amount" || affected[1] != "id" {
		t.Fatalf("affected columns=%v", affected)
	}
	if _, err := projected.TraceAffectedColumnsBySources(nil); err == nil {
		t.Fatal("expected empty source set error")
	}
}

func TestTraceAffectedColumnsFollowsSourceLineage(t *testing.T) {
	source,err:=NewTable([]TableColumn{{Name:"id"},{Name:"amount"},{Name:"label"}},nil)
	if err!=nil { t.Fatal(err) }
	value,err:=tableSelectColumns([]Value{TableValue(source),ListValue(TextValue("amount"),TextValue("id"))},NewEvaluationContext())
	if err!=nil { t.Fatal(err) }
	projected,_:=value.Table()
	affected,err:=projected.TraceAffectedColumns("amount")
	if err!=nil { t.Fatal(err) }
	if len(affected)!=1 || affected[0]!="amount" { t.Fatalf("affected=%v",affected) }
	affected,err=projected.TraceAffectedColumns("not_present")
	if err!=nil { t.Fatal(err) }
	if len(affected)!=0 { t.Fatalf("unexpected affected columns: %v",affected) }
}


func TestColumnLineageGraphFindPathPrefersShortestPath(t *testing.T) {
	graph := ColumnLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "n0", Operation: "Project", Column: "out"},
			{ID: "branch", PlanNodeID: "n1", Operation: "Join", Column: "middle"},
			{ID: "leaf", PlanNodeID: "n2", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "branch"},
			{From: "branch", To: "leaf"},
			{From: "root", To: "leaf"},
		},
	}
	path, ok := graph.FindPath("root", "leaf")
	if !ok || len(path) != 2 || path[0].ID != "root" || path[1].ID != "leaf" {
		t.Fatalf("FindPath should return the shortest path, got %#v (found=%v)", path, ok)
	}
}

func TestColumnLineageGraphTraversalUnknownNodeReturnsEmpty(t *testing.T) {
	graph := ColumnLineageGraph{
		Nodes: []ColumnLineageGraphNode{{ID: "known", PlanNodeID: "n0", Column: "known", Terminal: true}},
	}
	if got := graph.Upstream("missing"); len(got) != 0 {
		t.Fatalf("Upstream(missing)=%#v, want empty", got)
	}
	if got := graph.Downstream("missing"); len(got) != 0 {
		t.Fatalf("Downstream(missing)=%#v, want empty", got)
	}
	if path, ok := graph.FindPath("missing", "known"); ok || len(path) != 0 {
		t.Fatalf("FindPath with unknown start = %#v, %v", path, ok)
	}
}


// BenchmarkColumnLineageGraphFindPath measures traversal over large sparse
// lineage graphs. Graph construction is excluded from the timed section.
func BenchmarkColumnLineageGraphFindPath(b *testing.B) {
	for _, size := range []int{10000, 100000} {
		b.Run(fmt.Sprintf("nodes_%d", size), func(b *testing.B) {
			graph := ColumnLineageGraph{
				Nodes: make([]ColumnLineageGraphNode, size),
				Edges: make([]ColumnLineageGraphEdge, 0, size-1),
			}
			for i := 0; i < size; i++ {
				id := fmt.Sprintf("n%d", i)
				graph.Nodes[i] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Column: id}
				if i > 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmt.Sprintf("n%d", i-1), To: id})
				}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok := graph.FindPath("n0", fmt.Sprintf("n%d", size-1)); !ok {
					b.Fatal("expected path to exist")
				}
			}
		})
	}
}


func TestTableLineageGraphIndexSharedBFSQueries(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Operation: "Project", Column: "right"},
			{ID: "shared", PlanNodeID: "p3", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"},
			{From: "root", To: "right"},
			{From: "left", To: "shared"},
			{From: "right", To: "shared"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}

	upstream := index.Upstream("root")
	if len(upstream) != 3 || upstream[0].ID != "left" || upstream[1].ID != "right" || upstream[2].ID != "shared" {
		t.Fatalf("unexpected upstream traversal order: %#v", upstream)
	}
	downstream := index.Downstream("shared")
	if len(downstream) != 3 || downstream[0].ID != "root" || downstream[1].ID != "left" || downstream[2].ID != "right" {
		t.Fatalf("unexpected downstream traversal order: %#v", downstream)
	}

	path, ok := index.FindPath("root", "shared")
	if !ok || len(path) != 3 || path[0].ID != "root" || path[1].ID != "left" || path[2].ID != "shared" {
		t.Fatalf("unexpected deterministic shortest path: %#v (found=%v)", path, ok)
	}
	selfPath, ok := index.FindPath("shared", "shared")
	if !ok || len(selfPath) != 1 || selfPath[0].ID != "shared" {
		t.Fatalf("same-node path = %#v (found=%v), want the single node", selfPath, ok)
	}
	if _, ok := index.FindPath("shared", "root"); ok {
		t.Fatal("FindPath should not traverse against the output-to-input edge direction")
	}
}
func TestTableLineageGraphIndexContextTraversalBudgets(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Column: "mid"},
			{ID: "leaf", PlanNodeID: "p2", Column: "in", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "middle"}, {From: "middle", To: "leaf"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatalf("create graph index: %v", err) }

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.UpstreamWithContext(ctx, "root", LineageTraversalOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled traversal error = %v, want context.Canceled", err)
	}
	if _, _, err := index.FindPathWithContext(ctx, "root", "leaf", LineageTraversalOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled path error = %v, want context.Canceled", err)
	}

	if _, err := index.UpstreamWithContext(context.Background(), "root", LineageTraversalOptions{MaxStates: 2}); err == nil || !strings.Contains(err.Error(), "maximum states") {
		t.Fatalf("state budget error = %v, want maximum states error", err)
	}
	if _, _, err := index.FindPathWithContext(context.Background(), "root", "leaf", LineageTraversalOptions{MaxDepth: 1}); err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("depth budget error = %v, want maximum depth error", err)
	}

	got, err := index.UpstreamWithContext(context.Background(), "root", LineageTraversalOptions{MaxDepth: 2, MaxStates: 3})
	if err != nil || len(got) != 2 || got[0].ID != "middle" || got[1].ID != "leaf" {
		t.Fatalf("bounded traversal = %#v, %v", got, err)
	}
	if _, err := index.DownstreamWithContext(nil, "leaf", LineageTraversalOptions{}); err == nil {
		t.Fatal("nil context should be rejected")
	}
}
func TestTableLineageGraphTraversalValidatesOptionsBeforeLookup(t *testing.T) {
	graph := ColumnLineageGraph{Nodes: []ColumnLineageGraphNode{{ID: "only", PlanNodeID: "p0", Column: "value"}}}
	index, err := NewTableLineageGraphIndex(TableLineageGraph{Roots: []TableLineageRoot{{OutputName: "out", NodeID: "only"}}, Nodes: graph.Nodes})
	if err != nil { t.Fatalf("create graph index: %v", err) }
	if _, err := index.UpstreamWithContext(context.Background(), "missing", LineageTraversalOptions{MaxStates: -1}); err == nil {
		t.Fatal("negative traversal budget should fail even when the start node is missing")
	}
	if _, _, err := index.FindPathWithContext(context.Background(), "only", "only", LineageTraversalOptions{MaxDepth: -1}); err == nil {
		t.Fatal("negative traversal depth should fail for a same-node path")
	}
}


func TestTableLineageGraphIndexSharedBFSVisitorStopsOnDiscovery(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "root"},
			{ID: "left", PlanNodeID: "p1", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Column: "right"},
			{ID: "leaf", PlanNodeID: "p3", Column: "leaf"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"},
			{From: "root", To: "right"},
			{From: "left", To: "leaf"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}

	for _, direction := range []struct {
		reverse bool
		startID string
	}{{reverse: false, startID: "root"}, {reverse: true, startID: "leaf"}} {
		result, err := index.breadthFirst(context.Background(), index.positions[direction.startID], direction.reverse, LineageTraversalOptions{}, func(_, _ int) bool {
			return false
		})
		if err != nil {
			t.Fatalf("breadthFirst(reverse=%v): %v", direction.reverse, err)
		}
		if len(result.order) != 2 {
			t.Fatalf("breadthFirst(reverse=%v) visited %d nodes, want start plus first discovery", direction.reverse, len(result.order))
		}
	}
}


func TestTableLineageGraphIndexRandomDAGMatchesGraphQueries(t *testing.T) {
	for seed := int64(1); seed <= 24; seed++ {
		rng := rand.New(rand.NewSource(seed))
		const nodeCount = 24
		graph := ColumnLineageGraph{
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
			Edges: make([]ColumnLineageGraphEdge, 0, nodeCount*2),
		}
		for position := range graph.Nodes {
			id := fmt.Sprintf("n%d", position)
			graph.Nodes[position] = ColumnLineageGraphNode{
				ID: id, PlanNodeID: fmt.Sprintf("p%d", position), Column: id,
			}
		}
		// Edges only point from lower to higher positions, guaranteeing a DAG.
		// Keep insertion order deterministic so shortest-path tie breaking is
		// compared under exactly the same adjacency ordering.
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(7) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: graph.Nodes[from].ID, To: graph.Nodes[to].ID,
					})
				}
			}
		}
		if err := graph.Validate(); err != nil {
			t.Fatalf("seed %d: generated graph is invalid: %v", seed, err)
		}
		index, err := NewTableLineageGraphIndex(TableLineageGraph{
			Nodes: graph.Nodes, Edges: graph.Edges,
		})
		if err != nil {
			t.Fatalf("seed %d: create index: %v", seed, err)
		}

		for from := 0; from < nodeCount; from++ {
			startID := graph.Nodes[from].ID
			wantUpstream := graph.Upstream(startID)
			gotUpstream, err := index.UpstreamWithContext(context.Background(), startID, LineageTraversalOptions{})
			if err != nil {
				t.Fatalf("seed %d: indexed upstream(%s): %v", seed, startID, err)
			}
			if !reflect.DeepEqual(gotUpstream, wantUpstream) {
				t.Fatalf("seed %d: upstream(%s) mismatch\n got: %#v\nwant: %#v", seed, startID, gotUpstream, wantUpstream)
			}

			wantDownstream := graph.Downstream(startID)
			gotDownstream, err := index.DownstreamWithContext(context.Background(), startID, LineageTraversalOptions{})
			if err != nil {
				t.Fatalf("seed %d: indexed downstream(%s): %v", seed, startID, err)
			}
			if !reflect.DeepEqual(gotDownstream, wantDownstream) {
				t.Fatalf("seed %d: downstream(%s) mismatch\n got: %#v\nwant: %#v", seed, startID, gotDownstream, wantDownstream)
			}

			for to := 0; to < nodeCount; to++ {
				toID := graph.Nodes[to].ID
				wantPath, wantOK := graph.FindPath(startID, toID)
				gotPath, gotOK := index.FindPath(startID, toID)
				if gotOK != wantOK || !reflect.DeepEqual(gotPath, wantPath) {
					t.Fatalf("seed %d: path %s -> %s mismatch\n got: %#v (found=%v)\nwant: %#v (found=%v)", seed, startID, toID, gotPath, gotOK, wantPath, wantOK)
				}
			}
		}
	}
}


func TestTableLineageGraphIndexRandomDAGTraversalBudgets(t *testing.T) {
	for seed := int64(31); seed <= 42; seed++ {
		rng := rand.New(rand.NewSource(seed))
		const nodeCount = 20
		graph := TableLineageGraph{
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
			Edges: make([]ColumnLineageGraphEdge, 0, nodeCount*2),
		}
		for position := range graph.Nodes {
			id := fmt.Sprintf("budget-%d", position)
			graph.Nodes[position] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Column: id}
		}
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(5) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: graph.Nodes[from].ID, To: graph.Nodes[to].ID,
					})
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil {
			t.Fatalf("seed %d: create index: %v", seed, err)
		}

		for start := 0; start < nodeCount; start++ {
			unbounded, err := index.breadthFirst(context.Background(), start, false, LineageTraversalOptions{}, nil)
			if err != nil {
				t.Fatalf("seed %d start %d: unbounded traversal: %v", seed, start, err)
			}
			depths := make(map[int]int, len(unbounded.order))
			depths[start] = 0
			for _, position := range unbounded.order[1:] {
				parentDepth := -1
				for _, edge := range index.reverse[graph.Nodes[position].ID] {
					parent := index.positions[edge.From]
					if depth, ok := depths[parent]; ok && (parentDepth < 0 || depth < parentDepth) {
						parentDepth = depth
					}
				}
				if parentDepth < 0 {
					t.Fatalf("seed %d start %d: no discovered parent for %d", seed, start, position)
				}
				depths[position] = parentDepth + 1
			}

			for _, limit := range []int{1, 2, 4, 8, nodeCount} {
				_, boundedErr := index.breadthFirst(context.Background(), start, false, LineageTraversalOptions{MaxStates: limit}, nil)
				wantExceeded := len(unbounded.order) > limit
				if wantExceeded != (boundedErr != nil) {
					t.Fatalf("seed %d start %d maxStates %d: error=%v, wantExceeded=%v", seed, start, limit, boundedErr, wantExceeded)
				}
			}
			for _, limit := range []int{1, 2, 3, 4} {
				_, boundedErr := index.breadthFirst(context.Background(), start, false, LineageTraversalOptions{MaxDepth: limit}, nil)
				wantExceeded := false
				for _, depth := range depths {
					if depth > limit {
						wantExceeded = true
						break
					}
				}
				if wantExceeded != (boundedErr != nil) {
					t.Fatalf("seed %d start %d maxDepth %d: error=%v, wantExceeded=%v", seed, start, limit, boundedErr, wantExceeded)
				}
			}
		}
	}
}

func TestTableLineageGraphIndexTraversalCancellationDuringExpansion(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "root"},
			{ID: "a", PlanNodeID: "p1", Column: "a"},
			{ID: "b", PlanNodeID: "p2", Column: "b"},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "a"}, {From: "root", To: "b"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err = index.breadthFirst(ctx, index.positions["root"], false, LineageTraversalOptions{}, func(_, _ int) bool {
		cancel()
		return true
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("traversal cancellation error = %v, want context.Canceled", err)
	}
}


func TestLineageTraversalWorkspaceDenseVisitedMatchesMap(t *testing.T) {
	adjacency := [][]int{
		{1, 2, 3},
		{4, 5},
		{5, 6},
		{6},
		{7},
		{7},
		{7},
		nil,
	}
	run := func(dense bool, maxStates int) ([]int, error, *lineageTraversalWorkspace[int, int]) {
		workspace := &lineageTraversalWorkspace[int, int]{}
		if dense {
			workspace.denseStateCount = len(adjacency)
		}
		order := make([]int, 0, len(adjacency))
		err := walkLineageStates(
			context.Background(),
			0,
			0,
			maxStates,
			func(position, _ int) int { return position },
			func(position, _ int) error {
				order = append(order, position)
				return nil
			},
			func(position, depth int, enqueue *lineageStateEnqueuer[int, int]) error {
				for _, next := range adjacency[position] {
					if err := enqueue.enqueue(next, depth+1); err != nil {
						return err
					}
				}
				return nil
			},
			workspace,
		)
		return order, err, workspace
	}

	for _, maxStates := range []int{1, 2, 4, 7, 8} {
		mapOrder, mapErr, _ := run(false, maxStates)
		denseOrder, denseErr, denseWorkspace := run(true, maxStates)
		if !reflect.DeepEqual(denseOrder, mapOrder) {
			t.Fatalf("maxStates %d: dense order %v, map order %v", maxStates, denseOrder, mapOrder)
		}
		if (denseErr == nil) != (mapErr == nil) {
			t.Fatalf("maxStates %d: dense error %v, map error %v", maxStates, denseErr, mapErr)
		}
		if len(denseWorkspace.visited) != 0 || denseWorkspace.visitedCount != 0 {
			t.Fatalf("maxStates %d: dense workspace retained visited state: map=%d count=%d", maxStates, len(denseWorkspace.visited), denseWorkspace.visitedCount)
		}
		for position, stamp := range denseWorkspace.denseVisited {
			if stamp == denseWorkspace.denseGeneration {
				t.Fatalf("maxStates %d: dense workspace retained position %d in active generation", maxStates, position)
			}
		}
	}
}


func TestShouldUseDenseLineageVisited(t *testing.T) {
	cases := []struct {
		name       string
		nodes      int
		maxStates  int
		wantDense  bool
	}{
		{name: "small graph", nodes: 128, maxStates: 128, wantDense: false},
		{name: "large graph with tight budget", nodes: 4096, maxStates: 32, wantDense: false},
		{name: "large graph at coverage threshold", nodes: 4096, maxStates: 512, wantDense: true},
		{name: "large graph unbounded", nodes: 4096, maxStates: 4096, wantDense: true},
		{name: "zero budget", nodes: 4096, maxStates: 0, wantDense: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldUseDenseLineageVisited(tc.nodes, tc.maxStates); got != tc.wantDense {
				t.Fatalf("shouldUseDenseLineageVisited(%d, %d) = %v, want %v", tc.nodes, tc.maxStates, got, tc.wantDense)
			}
		})
	}
}

func TestTableLineageGraphIndexConcurrentBFS(t *testing.T) {
	const nodeCount = 512
	graph := TableLineageGraph{
		Nodes: make([]ColumnLineageGraphNode, nodeCount),
		Edges: make([]ColumnLineageGraphEdge, 0, nodeCount-1),
	}
	for position := range graph.Nodes {
		id := fmt.Sprintf("concurrent-%d", position)
		graph.Nodes[position] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Column: id}
		if position > 0 {
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: graph.Nodes[position-1].ID,
				To: id,
			})
		}
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}
	const workers = 24
	var wait sync.WaitGroup
	errorsFound := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			budget := 32
			start := nodeCount - budget
			wantCount := budget
			if worker%2 == 0 {
				budget = nodeCount
				start = 0
				wantCount = nodeCount
			}
			result, err := index.breadthFirst(context.Background(), start, false, LineageTraversalOptions{MaxStates: budget}, nil)
			if err != nil {
				errorsFound <- fmt.Errorf("worker %d: %w", worker, err)
				return
			}
			if len(result.order) != wantCount {
				errorsFound <- fmt.Errorf("worker %d: visited %d nodes, want %d", worker, len(result.order), wantCount)
			}
		}(worker)
	}
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		t.Error(err)
	}
}


func TestLineageTraversalWorkspaceGenerationReuse(t *testing.T) {
	workspace := &lineageTraversalWorkspace[int, int]{denseStateCount: 1024}
	workspace.reset(1024)
	firstGeneration := workspace.denseGeneration
	workspace.markVisited(17, 17)
	if !workspace.hasVisited(17, 17) {
		t.Fatal("marked position is not visible in its generation")
	}

	workspace.reset(1024)
	if workspace.denseGeneration == firstGeneration {
		t.Fatal("reset did not advance dense generation")
	}
	if workspace.hasVisited(17, 17) {
		t.Fatal("position from previous generation remained visited")
	}
	workspace.markVisited(17, 17)
	if !workspace.hasVisited(17, 17) {
		t.Fatal("position was not marked in reused generation")
	}

	workspace.denseGeneration = ^uint32(0)
	workspace.denseVisited[23] = workspace.denseGeneration
	workspace.reset(1024)
	if workspace.denseGeneration != 1 {
		t.Fatalf("generation after uint32 wrap = %d, want 1", workspace.denseGeneration)
	}
	if workspace.hasVisited(23, 23) {
		t.Fatal("generation wrap retained stale visited mark")
	}
}


func TestTableLineageGraphIndexBatchTraversal(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Column: "right"},
			{ID: "shared", PlanNodeID: "p3", Column: "shared"},
			{ID: "leaf-a", PlanNodeID: "p4", Column: "a", Terminal: true},
			{ID: "leaf-b", PlanNodeID: "p5", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"}, {From: "root", To: "right"},
			{From: "left", To: "shared"}, {From: "right", To: "shared"},
			{From: "shared", To: "leaf-a"}, {From: "shared", To: "leaf-b"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}

	upstream, err := index.UpstreamManyWithContext(context.Background(), []string{"left", "right", "left", "missing"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatalf("batch upstream: %v", err)
	}
	if len(upstream) != 3 || upstream[0].ID != "shared" || upstream[1].ID != "leaf-a" || upstream[2].ID != "leaf-b" {
		t.Fatalf("unexpected batch upstream order/content: %#v", upstream)
	}

	downstream, err := index.DownstreamManyWithContext(context.Background(), []string{"leaf-a", "leaf-b", "leaf-a"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatalf("batch downstream: %v", err)
	}
	if len(downstream) != 4 || downstream[0].ID != "root" || downstream[1].ID != "left" || downstream[2].ID != "right" || downstream[3].ID != "shared" {
		t.Fatalf("unexpected batch downstream order/content: %#v", downstream)
	}

	if _, err := index.UpstreamManyWithContext(context.Background(), []string{"left", "right"}, LineageTraversalOptions{MaxStates: 1}); err == nil {
		t.Fatal("batch traversal should enforce MaxStates independently for each root")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.DownstreamManyWithContext(ctx, []string{"leaf-a"}, LineageTraversalOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled batch traversal error = %v, want context.Canceled", err)
	}
}


func TestTableLineageGraphIndexMultiSourceTraversal(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Column: "right"},
			{ID: "shared", PlanNodeID: "p3", Column: "shared"},
			{ID: "leaf-a", PlanNodeID: "p4", Column: "a", Terminal: true},
			{ID: "leaf-b", PlanNodeID: "p5", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"}, {From: "root", To: "right"},
			{From: "left", To: "shared"}, {From: "right", To: "shared"},
			{From: "shared", To: "leaf-a"}, {From: "shared", To: "leaf-b"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}

	got, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"left", "right", "left", "missing"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatalf("multi-source upstream: %v", err)
	}
	wantIDs := []string{"shared", "leaf-a", "leaf-b"}
	if len(got.Nodes) != len(wantIDs) {
		t.Fatalf("multi-source nodes = %#v, want %v", got.Nodes, wantIDs)
	}
	for position, want := range wantIDs {
		if got.Nodes[position].ID != want {
			t.Fatalf("multi-source node[%d] = %q, want %q", position, got.Nodes[position].ID, want)
		}
	}
	if got.SourceByNode["shared"] != "left" || got.DepthByNode["shared"] != 1 {
		t.Fatalf("shared attribution = source %q depth %d, want left/1", got.SourceByNode["shared"], got.DepthByNode["shared"])
	}
	if got.SourceByNode["leaf-a"] != "left" || got.DepthByNode["leaf-a"] != 2 {
		t.Fatalf("leaf attribution = source %q depth %d, want left/2", got.SourceByNode["leaf-a"], got.DepthByNode["leaf-a"])
	}

	downstream, err := index.DownstreamMultiSourceWithContext(context.Background(), []string{"leaf-a", "leaf-b"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatalf("multi-source downstream: %v", err)
	}
	if len(downstream.Nodes) != 4 || downstream.Nodes[0].ID != "root" || downstream.Nodes[1].ID != "left" || downstream.Nodes[2].ID != "right" || downstream.Nodes[3].ID != "shared" {
		t.Fatalf("unexpected multi-source downstream nodes: %#v", downstream.Nodes)
	}
	if downstream.SourceByNode["shared"] != "leaf-a" || downstream.DepthByNode["shared"] != 1 {
		t.Fatalf("downstream tie attribution = source %q depth %d, want leaf-a/1", downstream.SourceByNode["shared"], downstream.DepthByNode["shared"])
	}

	if _, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"left", "right"}, LineageTraversalOptions{MaxStates: 2}); err == nil || !strings.Contains(err.Error(), "maximum states") {
		t.Fatalf("multi-source state budget error = %v, want maximum states error", err)
	}
	if _, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"left", "right"}, LineageTraversalOptions{MaxDepth: 1}); err == nil || !strings.Contains(err.Error(), "maximum depth") {
		t.Fatalf("multi-source depth budget error = %v, want maximum depth error", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.DownstreamMultiSourceWithContext(ctx, []string{"leaf-a"}, LineageTraversalOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled multi-source error = %v, want context.Canceled", err)
	}
}


func TestTableLineageGraphIndexMultiSourceMatchesBatchUnion(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		rng := rand.New(rand.NewSource(seed))
		graph := TableLineageGraph{}
		for position := 0; position < 24; position++ {
			graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", position), PlanNodeID: fmt.Sprintf("p%d", position), Column: fmt.Sprintf("c%d", position),
			})
		}
		for from := 0; from < len(graph.Nodes); from++ {
			for to := from + 1; to < len(graph.Nodes); to++ {
				if rng.Intn(5) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: graph.Nodes[from].ID, To: graph.Nodes[to].ID})
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil {
			t.Fatalf("seed %d: create index: %v", seed, err)
		}
		starts := []string{graph.Nodes[rng.Intn(8)].ID, graph.Nodes[8+rng.Intn(8)].ID, graph.Nodes[16+rng.Intn(8)].ID}
		for _, reverse := range []bool{false, true} {
			var want []ColumnLineageGraphNode
			var got LineageMultiSourceResult
			if reverse {
				want = index.DownstreamMany(starts)
				got, err = index.DownstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{})
			} else {
				want = index.UpstreamMany(starts)
				got, err = index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{})
			}
			if err != nil {
				t.Fatalf("seed %d reverse=%v: multi-source: %v", seed, reverse, err)
			}
			if len(got.Nodes) != len(want) {
				t.Fatalf("seed %d reverse=%v: multi-source count %d, batch union count %d", seed, reverse, len(got.Nodes), len(want))
			}
			for position := range want {
				if got.Nodes[position].ID != want[position].ID {
					t.Fatalf("seed %d reverse=%v: node[%d]=%q, batch union=%q", seed, reverse, position, got.Nodes[position].ID, want[position].ID)
				}
				if got.SourceByNode[want[position].ID] == "" || got.DepthByNode[want[position].ID] < 1 {
					t.Fatalf("seed %d reverse=%v: missing source/depth attribution for %q", seed, reverse, want[position].ID)
				}
			}
		}
	}
}


func TestTableLineageGraphIndexMultiSourcePathWitness(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "seed-a", PlanNodeID: "p0", Column: "a"},
			{ID: "seed-b", PlanNodeID: "p1", Column: "b"},
			{ID: "left", PlanNodeID: "p2", Column: "left"},
			{ID: "right", PlanNodeID: "p3", Column: "right"},
			{ID: "target", PlanNodeID: "p4", Column: "target"},
			{ID: "leaf", PlanNodeID: "p5", Column: "leaf"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "seed-a", To: "left"},
			{From: "seed-a", To: "right"},
			{From: "seed-b", To: "right"},
			{From: "left", To: "target"},
			{From: "right", To: "target"},
			{From: "target", To: "leaf"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create graph index: %v", err)
	}
	result, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"seed-a", "seed-b"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatalf("multi-source traversal: %v", err)
	}
	path, found := result.PathTo("leaf")
	if !found {
		t.Fatal("expected a path witness for leaf")
	}
	want := []string{"seed-a", "left", "target", "leaf"}
	if !reflect.DeepEqual(path, want) {
		t.Fatalf("path = %v, want deterministic shortest path %v", path, want)
	}
	if result.SourceByNode["leaf"] != "seed-a" || result.DepthByNode["leaf"] != len(path)-1 {
		t.Fatalf("leaf attribution source=%q depth=%d path=%v", result.SourceByNode["leaf"], result.DepthByNode["leaf"], path)
	}
	// The first equal-length route through seed-a's left edge must remain
	// deterministic across repeated queries.
	for attempt := 0; attempt < 5; attempt++ {
		repeated, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"seed-a", "seed-b"}, LineageTraversalOptions{})
		if err != nil {
			t.Fatalf("repeat traversal: %v", err)
		}
		got, ok := repeated.PathTo("leaf")
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("repeat %d path=%v found=%v, want %v", attempt, got, ok, want)
		}
	}
	if _, found := result.PathTo("seed-a"); found {
		t.Fatal("seed nodes are intentionally excluded from reached-node path lookup")
	}
	if _, found := result.PathTo("not-reached"); found {
		t.Fatal("unreached node unexpectedly has a path")
	}
	if _, _, err := result.PathToWithContext(context.Background(), "leaf", 2); err == nil || !strings.Contains(err.Error(), "maximum node count") {
		t.Fatalf("bounded path error = %v, want maximum node count", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := result.PathToWithContext(ctx, "leaf", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled path error = %v, want context.Canceled", err)
	}
}

func TestLineageMultiSourcePathWitnessRejectsCorruption(t *testing.T) {
	result := LineageMultiSourceResult{
		SourceByNode: map[string]string{"a": "seed", "b": "seed"},
		PreviousByNode: map[string]string{"a": "b", "b": "a"},
	}
	if _, found := result.PathTo("a"); found {
		t.Fatal("cyclic witness must not produce a path")
	}
	result.PreviousByNode = map[string]string{"a": "missing"}
	if _, found := result.PathTo("a"); found {
		t.Fatal("incomplete witness must not produce a path")
	}
}


func TestTableLineageGraphIndexRandomizedMultiSourcePathWitnesses(t *testing.T) {
	for seed := int64(31); seed <= 50; seed++ {
		rng := rand.New(rand.NewSource(seed))
		graph := TableLineageGraph{}
		for position := 0; position < 32; position++ {
			graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
				ID: fmt.Sprintf("w%d", position), PlanNodeID: fmt.Sprintf("wp%d", position), Column: fmt.Sprintf("wc%d", position),
			})
		}
		edgeSet := make(map[[2]int]bool)
		for from := 0; from < len(graph.Nodes); from++ {
			for to := from + 1; to < len(graph.Nodes); to++ {
				if rng.Intn(4) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: graph.Nodes[from].ID, To: graph.Nodes[to].ID})
					edgeSet[[2]int{from, to}] = true
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil {
			t.Fatalf("seed %d: create index: %v", seed, err)
		}
		starts := []string{graph.Nodes[0].ID, graph.Nodes[8].ID, graph.Nodes[16].ID, graph.Nodes[24].ID}
		for _, reverse := range []bool{false, true} {
			var result LineageMultiSourceResult
			if reverse {
				result, err = index.DownstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{})
			} else {
				result, err = index.UpstreamMultiSourceWithContext(context.Background(), starts, LineageTraversalOptions{})
			}
			if err != nil {
				t.Fatalf("seed %d reverse=%v: traverse: %v", seed, reverse, err)
			}
			adjacency := make([][]int, len(graph.Nodes))
			for _, edge := range graph.Edges {
				from, to := -1, -1
				for position, candidate := range graph.Nodes {
					if candidate.ID == edge.From { from = position }
					if candidate.ID == edge.To { to = position }
				}
				if reverse { from, to = to, from }
				adjacency[from] = append(adjacency[from], to)
			}
			referenceDistances := make([][]int, len(starts))
			for startIndex, startID := range starts {
				startPosition := -1
				for position, candidate := range graph.Nodes {
					if candidate.ID == startID { startPosition = position; break }
				}
				distances := make([]int, len(graph.Nodes))
				for position := range distances { distances[position] = -1 }
				distances[startPosition] = 0
				queue := []int{startPosition}
				for head := 0; head < len(queue); head++ {
					for _, next := range adjacency[queue[head]] {
						if distances[next] >= 0 { continue }
						distances[next] = distances[queue[head]] + 1
						queue = append(queue, next)
					}
				}
				referenceDistances[startIndex] = distances
			}
			startPositions := make(map[int]bool, len(starts))
			for _, startID := range starts {
				for position, candidate := range graph.Nodes {
					if candidate.ID == startID { startPositions[position] = true; break }
				}
			}
			for _, node := range result.Nodes {
				nodePosition := -1
				for position, candidate := range graph.Nodes {
					if candidate.ID == node.ID { nodePosition = position; break }
				}
				bestDistance, bestSource := -1, ""
				for startIndex, distances := range referenceDistances {
					distance := distances[nodePosition]
					if distance >= 0 && (bestDistance < 0 || distance < bestDistance) {
						bestDistance = distance
						bestSource = starts[startIndex]
					}
				}
				if startPositions[nodePosition] {
					t.Fatalf("seed %d reverse=%v: seed %q leaked into reached results", seed, reverse, node.ID)
				}
				if bestDistance != result.DepthByNode[node.ID] || bestSource != result.SourceByNode[node.ID] {
					t.Fatalf("seed %d reverse=%v node=%q got source=%q depth=%d, reference source=%q depth=%d", seed, reverse, node.ID, result.SourceByNode[node.ID], result.DepthByNode[node.ID], bestSource, bestDistance)
				}
				path, found := result.PathTo(node.ID)
				if !found {
					t.Fatalf("seed %d reverse=%v: missing path for %q", seed, reverse, node.ID)
				}
				source := result.SourceByNode[node.ID]
				if path[0] != source || path[len(path)-1] != node.ID {
					t.Fatalf("seed %d reverse=%v: path endpoints %v disagree with source=%q node=%q", seed, reverse, path, source, node.ID)
				}
				if len(path)-1 != result.DepthByNode[node.ID] {
					t.Fatalf("seed %d reverse=%v: path length %d disagrees with depth %d for %q", seed, reverse, len(path)-1, result.DepthByNode[node.ID], node.ID)
				}
				for position := 0; position+1 < len(path); position++ {
					from, to := -1, -1
					for graphPosition := range graph.Nodes {
						if graph.Nodes[graphPosition].ID == path[position] { from = graphPosition }
						if graph.Nodes[graphPosition].ID == path[position+1] { to = graphPosition }
					}
					if from < 0 || to < 0 {
						t.Fatalf("seed %d: path contains unknown node: %v", seed, path)
					}
					edge := [2]int{from, to}
					if reverse { edge = [2]int{to, from} }
					if !edgeSet[edge] {
						t.Fatalf("seed %d reverse=%v: witness step %q -> %q is not a graph edge", seed, reverse, path[position], path[position+1])
					}
				}
			}
		}
	}
}


func TestLineageMultiSourcePathToManyWithContext(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "seed", PlanNodeID: "p0", Column: "seed"},
			{ID: "a", PlanNodeID: "p1", Column: "a"},
			{ID: "b", PlanNodeID: "p2", Column: "b"},
			{ID: "target", PlanNodeID: "p3", Column: "target"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "seed", To: "a"},
			{From: "seed", To: "b"},
			{From: "a", To: "target"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatal(err)
	}
	result, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"seed"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	paths, err := result.PathToManyWithContext(context.Background(), []string{"target", "b", "target", "missing"}, 5)
	if err != nil {
		t.Fatalf("batch path reconstruction: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("batch paths = %#v, want only two reached unique targets", paths)
	}
	if want := []string{"seed", "a", "target"}; !reflect.DeepEqual(paths["target"], want) {
		t.Fatalf("target path = %v, want %v", paths["target"], want)
	}
	if want := []string{"seed", "b"}; !reflect.DeepEqual(paths["b"], want) {
		t.Fatalf("b path = %v, want %v", paths["b"], want)
	}
	paths["target"][0] = "mutated"
	again, err := result.PathToManyWithContext(context.Background(), []string{"target"}, 3)
	if err != nil || again["target"][0] != "seed" {
		t.Fatalf("batch paths must be detached: paths=%v err=%v", again, err)
	}
	if partial, err := result.PathToManyWithContext(context.Background(), []string{"target", "b"}, 4); err == nil || partial != nil {
		t.Fatalf("aggregate budget should fail atomically, got paths=%v err=%v", partial, err)
	}
	if _, err := result.PathToManyWithContext(context.Background(), nil, -1); err == nil {
		t.Fatal("negative aggregate budget should fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if partial, err := result.PathToManyWithContext(ctx, []string{"target"}, 3); !errors.Is(err, context.Canceled) || partial != nil {
		t.Fatalf("cancelled batch = %v, %v", partial, err)
	}
}


func TestLineageMultiSourcePathToManyConcurrentReaders(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "root"},
			{ID: "left", PlanNodeID: "p1", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Column: "right"},
			{ID: "leaf", PlanNodeID: "p3", Column: "leaf"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"},
			{From: "root", To: "right"},
			{From: "left", To: "leaf"},
			{From: "right", To: "leaf"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatal(err)
	}
	result, err := index.UpstreamMultiSourceWithContext(context.Background(), []string{"root"}, LineageTraversalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const readers = 24
	const iterations = 40
	var wg sync.WaitGroup
	errs := make(chan error, readers)
	for reader := 0; reader < readers; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for iteration := 0; iteration < iterations; iteration++ {
				paths, err := result.PathToManyWithContext(context.Background(), []string{"leaf", "left", "right"}, 12)
				if err != nil {
					errs <- err
					return
				}
				if len(paths) != 3 || paths["leaf"][0] != "root" || paths["leaf"][len(paths["leaf"])-1] != "leaf" {
					errs <- fmt.Errorf("unexpected concurrent batch paths: %#v", paths)
					return
				}
				paths["leaf"][0] = "caller-owned"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	original, found := result.PathTo("leaf")
	if !found || original[0] != "root" {
		t.Fatalf("concurrent callers modified detached result: path=%v found=%v", original, found)
	}
}


func TestColumnLineageGraphRejectsNegativeInputIndex(t *testing.T) {
	graph := ColumnLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID:"out", PlanNodeID:"p0", Column:"out"},
			{ID:"source", PlanNodeID:"p1", Column:"source", Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"out", To:"source", SourceInputIndex:-1}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "negative source input index") {
		t.Fatalf("expected negative source input index error, got %v", err)
	}
	encoded := []byte(`{"outputName":"out","nodes":[{"id":"out","planNodeId":"p0","column":"out"},{"id":"source","planNodeId":"p1","column":"source","terminal":true}],"edges":[{"from":"out","to":"source","sourceInputIndex":-1}]}`)
	var decoded ColumnLineageGraph
	if err := json.Unmarshal(encoded, &decoded); err == nil || !strings.Contains(err.Error(), "negative source input index") {
		t.Fatalf("JSON decoder accepted negative source input index: %v", err)
	}
}


// TestImpactPathResultsDetachNodeAndEdgeMetadata checks that moving deep copies
// from every DFS visit to the result boundary does not expose index-owned slices.
func TestImpactPathResultsDetachNodeAndEdgeMetadata(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out", NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root", PlanNodeID:"p0", Column:"out", SourcePath:[]string{"root-field"}},
			{ID:"leaf", PlanNodeID:"p1", Column:"value", Terminal:true, SourcePath:[]string{"leaf-field"}},
		},
		Edges: []ColumnLineageGraphEdge{{
			From:"root", To:"leaf", SourceInputIndex:0,
			SourcePath:[]string{"nested"}, References:[]ColumnDependencyReference{{Column:"value"}},
		}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	impacts, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{PlanNodeID:"p1", SourceName:"value"})
	if err != nil { t.Fatal(err) }
	if len(impacts) != 1 { t.Fatalf("got %d impacts, want 1", len(impacts)) }

	impacts[0].Path[0].SourcePath[0] = "mutated-node"
	impacts[0].Path[1].SourcePath[0] = "mutated-leaf"
	impacts[0].EdgePath[0].SourcePath[0] = "mutated-edge"
	impacts[0].EdgePath[0].References[0].Column = "mutated-reference"

	snapshot := index.Graph()
	if snapshot.Nodes[0].SourcePath[0] != "root-field" || snapshot.Nodes[1].SourcePath[0] != "leaf-field" {
		t.Fatalf("impact result mutated indexed node metadata: %#v", snapshot.Nodes)
	}
	if snapshot.Edges[0].SourcePath[0] != "nested" || snapshot.Edges[0].References[0].Column != "value" {
		t.Fatalf("impact result mutated indexed edge metadata: %#v", snapshot.Edges[0])
	}
}

func TestTraceColumnImpactPathsWithContextBudgets(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out", NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root", PlanNodeID:"p0", Column:"out"},
			{ID:"middle", PlanNodeID:"p1", Column:"middle"},
			{ID:"leaf", PlanNodeID:"p2", Column:"value", Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"root",To:"middle"},{From:"middle",To:"leaf"}},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	query := TableColumnImpactQuery{PlanNodeID:"p2",SourceName:"value"}
	if _, err := index.TraceColumnImpactPathsWithContext(context.Background(), query); err != nil {
		t.Fatalf("unbounded context query: %v",err)
	}
	ctx,cancel := context.WithCancel(context.Background())
	cancel()
	if got,err := index.TraceColumnImpactPathsWithContext(ctx,query); !errors.Is(err,context.Canceled) || got != nil {
		t.Fatalf("cancelled query = %#v, %v; want nil, context.Canceled",got,err)
	}
	if _,err := index.TraceColumnImpactPathsWithContext(context.Background(),TableColumnImpactQuery{PlanNodeID:"p2",SourceName:"value",MaxDepth:1}); err == nil || !strings.Contains(err.Error(),"maximum depth") {
		t.Fatalf("depth budget error = %v, want maximum depth",err)
	}
	if _,err := index.TraceColumnImpactPathsWithContext(context.Background(),TableColumnImpactQuery{PlanNodeID:"p2",SourceName:"value",MaxStates:2}); err == nil || !strings.Contains(err.Error(),"maximum states") {
		t.Fatalf("state budget error = %v, want maximum states",err)
	}
	if _,err := index.TraceColumnImpactPathsWithContext(context.Background(),TableColumnImpactQuery{PlanNodeID:"p2",SourceName:"value",MaxStates:-1}); err == nil {
		t.Fatal("negative state budget should fail")
	}
}

func TestDiffTableLineageGraphsReportsChangedEdgeMetadata(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out",NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root",PlanNodeID:"p0",Column:"out"},
			{ID:"leaf",PlanNodeID:"p1",Column:"value",Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"root",To:"leaf",SourceInputIndex:0,References:[]ColumnDependencyReference{{Column:"old",AccessKind:"field"}}}},
	}
	after := before
	after.Nodes = append([]ColumnLineageGraphNode(nil), before.Nodes...)
	after.Edges = append([]ColumnLineageGraphEdge(nil), before.Edges...)
	after.Edges[0].References = append([]ColumnDependencyReference(nil), before.Edges[0].References...)
	after.Edges[0].References[0].Column = "new"
	diff,err := DiffTableLineageGraphs(before,after)
	if err != nil { t.Fatal(err) }
	if len(diff.ChangedEdges)!=1 || len(diff.AddedEdges)!=0 || len(diff.RemovedEdges)!=0 {
		t.Fatalf("edge metadata diff = %#v",diff)
	}
	change:=diff.ChangedEdges[0]
	if change.Before.References[0].Column!="old" || change.After.References[0].Column!="new" {
		t.Fatalf("changed edge snapshots = %#v",change)
	}
	encoded,err:=json.Marshal(diff)
	if err!=nil { t.Fatal(err) }
	var decoded TableLineageGraphDiff
	if err:=json.Unmarshal(encoded,&decoded); err!=nil { t.Fatal(err) }
	if !reflect.DeepEqual(decoded.ChangedEdges,diff.ChangedEdges) {
		t.Fatalf("JSON round trip changed edge diff: %#v",decoded.ChangedEdges)
	}
}

func BenchmarkTraceColumnImpactPathsHighFanOut(b *testing.B) {
	const branches = 128
	graph := TableLineageGraph{Roots: []TableLineageRoot{{OutputName:"out", NodeID:"root"}}}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID:"root", PlanNodeID:"p0", Column:"out"})
	for i := 0; i < branches; i++ {
		id := fmt.Sprintf("branch-%03d", i)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID:id, PlanNodeID:id, Column:"value"})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From:"root", To:id, SourceInputIndex:i})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From:id, To:"leaf", SourceInputIndex:0})
	}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID:"leaf", PlanNodeID:"source", Column:"value", Terminal:true})
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { b.Fatal(err) }
	query := TableColumnImpactQuery{PlanNodeID:"source", SourceName:"value", MaxPaths:branches, MaxStates:branches*3+1}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paths, err := index.TraceColumnImpactPaths(query)
		if err != nil { b.Fatal(err) }
		if len(paths) != branches { b.Fatalf("got %d paths, want %d", len(paths), branches) }
	}
}


func TestTraceColumnImpactPathsRandomDAGMatchesIndependentDFS(t *testing.T) {
	for seed := int64(1); seed <= 32; seed++ {
		rng := rand.New(rand.NewSource(seed))
		const nodeCount = 12
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName:"value", NodeID:"n0"}},
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for position := range graph.Nodes {
			graph.Nodes[position] = ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", position),
				PlanNodeID: fmt.Sprintf("p%d", position),
				Column: "value",
				Terminal: position == nodeCount-1,
			}
		}
		// A chain guarantees at least one route; extra forward edges create
		// branching and convergence without introducing cycles.
		for from := 0; from < nodeCount-1; from++ {
			for to := from+1; to < nodeCount; to++ {
				if to == from+1 || rng.Intn(5) == 0 {
					edge := ColumnLineageGraphEdge{
						From: graph.Nodes[from].ID,
						To: graph.Nodes[to].ID,
						SourceInputIndex: (from + to) % 3,
					}
					if rng.Intn(2) == 0 {
						edge.SourcePath = []string{"source", fmt.Sprintf("column-%d", to)}
					}
					graph.Edges = append(graph.Edges, edge)
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil {
			t.Fatalf("seed %d: create graph index: %v", seed, err)
		}

		type expectedPath struct {
			nodes []string
			inputs []int
			sourcePath []string
		}
		var want []expectedPath
		var walk func(string, []string, []int, []string)
		walk = func(nodeID string, nodes []string, inputs []int, sourcePath []string) {
			nodes = append(nodes, nodeID)
			if nodeID == graph.Nodes[nodeCount-1].ID {
				want = append(want, expectedPath{
					nodes: append([]string(nil), nodes...),
					inputs: append([]int(nil), inputs...),
					sourcePath: append([]string(nil), sourcePath...),
				})
				return
			}
			for _, edge := range graph.Edges {
				if edge.From != nodeID { continue }
				nextInputs := append(append([]int(nil), inputs...), edge.SourceInputIndex)
				nextSourcePath := append(append([]string(nil), sourcePath...), edge.SourcePath...)
				walk(edge.To, nodes, nextInputs, nextSourcePath)
			}
		}
		walk("n0", nil, nil, nil)

		got, err := index.TraceColumnImpactPaths(TableColumnImpactQuery{
			PlanNodeID: "p11",
			SourceName: "value",
			MaxPaths: len(want),
		})
		if err != nil {
			t.Fatalf("seed %d: trace paths: %v", seed, err)
		}
		if len(got) != len(want) {
			t.Fatalf("seed %d: got %d paths, want %d", seed, len(got), len(want))
		}
		for pathIndex := range want {
			actual := got[pathIndex]
			ids := make([]string, len(actual.Path))
			for nodeIndex, node := range actual.Path { ids[nodeIndex] = node.ID }
			if !reflect.DeepEqual(ids, want[pathIndex].nodes) ||
				!reflect.DeepEqual(actual.InputPath, want[pathIndex].inputs) ||
				!reflect.DeepEqual(actual.SourcePath, want[pathIndex].sourcePath) ||
				len(actual.EdgePath) != len(want[pathIndex].inputs) {
				t.Fatalf("seed %d path %d mismatch: nodes=%v inputs=%v sourcePath=%v edges=%d; want %#v",
					seed, pathIndex, ids, actual.InputPath, actual.SourcePath, len(actual.EdgePath), want[pathIndex])
			}
			for edgeIndex, edge := range actual.EdgePath {
				if edge.From != want[pathIndex].nodes[edgeIndex] ||
					edge.To != want[pathIndex].nodes[edgeIndex+1] ||
					edge.SourceInputIndex != want[pathIndex].inputs[edgeIndex] {
					t.Fatalf("seed %d path %d edge %d mismatch: %#v", seed, pathIndex, edgeIndex, edge)
				}
			}
		}
	}
}


func TestTraceColumnImpactPathsValidatesPathLimitAndSharesStateBudget(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "left", NodeID: "root-left"},
			{OutputName: "right", NodeID: "root-right"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root-left", PlanNodeID: "p-left", Column: "left"},
			{ID: "root-right", PlanNodeID: "p-right", Column: "right"},
			{ID: "source", PlanNodeID: "p-source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root-left", To: "source"},
			{From: "root-right", To: "source"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	query := TableColumnImpactQuery{PlanNodeID: "p-source", SourceName: "value", MaxPaths: -1}
	if _, err := index.TraceColumnImpactPaths(query); err == nil || !strings.Contains(err.Error(), "path limit cannot be negative") {
		t.Fatalf("negative path limit error = %v", err)
	}
	query.MaxPaths = 2
	query.MaxStates = 3
	if _, err := index.TraceColumnImpactPaths(query); err == nil || !strings.Contains(err.Error(), "maximum states") {
		t.Fatalf("shared state budget error = %v, want maximum states", err)
	}
	query.MaxStates = 4
	got, err := index.TraceColumnImpactPaths(query)
	if err != nil { t.Fatalf("exact shared state budget: %v", err) }
	if len(got) != 2 || got[0].OutputName != "left" || got[1].OutputName != "right" {
		t.Fatalf("multi-root impacts = %#v", got)
	}
}


func TestDiffTableLineageGraphsReportsChangedOutputSourceMetadata(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"out", NodeID:"root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"root", PlanNodeID:"p-root", Column:"out"},
			{ID:"source", PlanNodeID:"p-source", Column:"value", Operation:"scan", Terminal:true},
		},
		Edges: []ColumnLineageGraphEdge{{From:"root", To:"source"}},
	}
	after := before
	after.Nodes = append([]ColumnLineageGraphNode(nil), before.Nodes...)
	after.Nodes[1].Operation = "remote-scan"
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil { t.Fatal(err) }
	if len(diff.OutputChanges) != 1 {
		t.Fatalf("output changes = %#v", diff.OutputChanges)
	}
	change := diff.OutputChanges[0]
	if change.ChangeKind != "changed" || len(change.ChangedSources) != 1 ||
		change.ChangedSources[0].Before.Operation != "scan" ||
		change.ChangedSources[0].After.Operation != "remote-scan" {
		t.Fatalf("source metadata change missing: %#v", change)
	}
	encoded, err := json.Marshal(diff)
	if err != nil { t.Fatal(err) }
	var decoded TableLineageGraphDiff
	if err := json.Unmarshal(encoded, &decoded); err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(decoded.OutputChanges, diff.OutputChanges) {
		t.Fatalf("JSON round trip changed output source metadata diff: %#v", decoded.OutputChanges)
	}
}


func TestDiffTableLineageGraphsDetachesNestedMetadata(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p-root", Column: "out"},
			{ID: "source", PlanNodeID: "p-source", Column: "value", Operation: "scan", SourcePath: []string{"table", "column"}, Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source", SourcePath: []string{"table", "column"}}},
	}
	after := cloneTableLineageGraph(before)
	after.Nodes[1].Operation = "remote-scan"
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.ChangedNodes) != 1 || len(diff.OutputChanges) != 1 || len(diff.OutputChanges[0].ChangedSources) != 1 {
		t.Fatalf("unexpected diff shape: %#v", diff)
	}
	// Mutating either input after diff construction must not rewrite the
	// returned before/after node or dependency-source snapshots.
	before.Nodes[1].SourcePath[0] = "mutated-before"
	after.Nodes[1].SourcePath[0] = "mutated-after"
	got := diff.OutputChanges[0].ChangedSources[0]
	if !reflect.DeepEqual(got.Before.Path, []string{"table", "column"}) ||
		!reflect.DeepEqual(got.After.Path, []string{"table", "column"}) {
		t.Fatalf("dependency source snapshots alias input graphs: before=%v after=%v", got.Before.Path, got.After.Path)
	}
	if !reflect.DeepEqual(diff.ChangedNodes[0].Before.SourcePath, []string{"table", "column"}) ||
		!reflect.DeepEqual(diff.ChangedNodes[0].After.SourcePath, []string{"table", "column"}) {
		t.Fatalf("changed node snapshots alias input graphs: %#v", diff.ChangedNodes[0])
	}
	if len(diff.AddedEdges) != 0 || len(diff.RemovedEdges) != 0 {
		t.Fatalf("unexpected edge changes: added=%#v removed=%#v", diff.AddedEdges, diff.RemovedEdges)
	}
}


func TestDiffTableLineageGraphsDetachesAddedAndRemovedRecords(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p-root", Column: "out"},
			{ID: "removed", PlanNodeID: "p-removed", Column: "old", SourcePath: []string{"old-table", "old-column"}, Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "removed", SourceInputIndex: 0, SourcePath: []string{"old-edge", "path"}, References: []ColumnDependencyReference{{Column: "old-ref", AccessKind: "field"}}},
		},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p-root", Column: "out"},
			{ID: "added", PlanNodeID: "p-added", Column: "new", SourcePath: []string{"new-table", "new-column"}, Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "added", SourceInputIndex: 0, SourcePath: []string{"new-edge", "path"}, References: []ColumnDependencyReference{{Column: "new-ref", AccessKind: "field"}}},
		},
	}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.AddedNodes) != 1 || len(diff.RemovedNodes) != 1 ||
		len(diff.AddedEdges) != 1 || len(diff.RemovedEdges) != 1 {
		t.Fatalf("unexpected added/removed diff: %#v", diff)
	}
	before.Nodes[1].SourcePath[0] = "mutated-old-node"
	before.Edges[0].SourcePath[0] = "mutated-old-edge"
	after.Nodes[1].SourcePath[0] = "mutated-new-node"
	after.Edges[0].SourcePath[0] = "mutated-new-edge"
	if !reflect.DeepEqual(diff.RemovedNodes[0].SourcePath, []string{"old-table", "old-column"}) {
		t.Fatalf("removed node snapshot aliases input: %v", diff.RemovedNodes[0].SourcePath)
	}
	if !reflect.DeepEqual(diff.AddedNodes[0].SourcePath, []string{"new-table", "new-column"}) {
		t.Fatalf("added node snapshot aliases input: %v", diff.AddedNodes[0].SourcePath)
	}
	if !reflect.DeepEqual(diff.RemovedEdges[0].SourcePath, []string{"old-edge", "path"}) {
		t.Fatalf("removed edge snapshot aliases input: %v", diff.RemovedEdges[0].SourcePath)
	}
	if !reflect.DeepEqual(diff.AddedEdges[0].SourcePath, []string{"new-edge", "path"}) {
		t.Fatalf("added edge snapshot aliases input: %v", diff.AddedEdges[0].SourcePath)
	}
	if diff.RemovedEdges[0].References[0].Column != "old-ref" ||
		diff.RemovedEdges[0].References[0].AccessKind != "field" {
		t.Fatalf("removed edge references snapshot aliases input: %#v", diff.RemovedEdges[0].References)
	}
	if diff.AddedEdges[0].References[0].Column != "new-ref" ||
		diff.AddedEdges[0].References[0].AccessKind != "field" {
		t.Fatalf("added edge references snapshot aliases input: %#v", diff.AddedEdges[0].References)
	}
	before.Edges[0].References[0].Column = "mutated-old-ref"
	before.Edges[0].References[0].AccessKind = "mutated-old-kind"
	after.Edges[0].References[0].Column = "mutated-new-ref"
	after.Edges[0].References[0].AccessKind = "mutated-new-kind"
	if diff.RemovedEdges[0].References[0].Column != "old-ref" ||
		diff.RemovedEdges[0].References[0].AccessKind != "field" {
		t.Fatalf("removed edge reference payload aliases input: %#v", diff.RemovedEdges[0].References)
	}
	if diff.AddedEdges[0].References[0].Column != "new-ref" ||
		diff.AddedEdges[0].References[0].AccessKind != "field" {
		t.Fatalf("added edge reference payload aliases input: %#v", diff.AddedEdges[0].References)
	}
}


func TestDiffTableLineageGraphsReportsRootAndUnresolvedTransitions(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out", Unresolved: false},
			{ID: "leaf", PlanNodeID: "p1", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "leaf", SourceInputIndex: 0}},
	}
	// Terminal and unresolved are mutually exclusive stopping conditions, so the
	// transition replaces the terminal state rather than adding to it.
	after := cloneTableLineageGraph(before)
	after.Nodes[1].Terminal = false
	after.Nodes[1].Unresolved = true
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.ChangedNodes) != 1 || diff.ChangedNodes[0].Before.Unresolved ||
		!diff.ChangedNodes[0].After.Unresolved {
		t.Fatalf("unresolved transition missing from node diff: %#v", diff.ChangedNodes)
	}
	if len(diff.OutputChanges) != 1 || diff.OutputChanges[0].ChangeKind != "changed" ||
		!diff.OutputChanges[0].AfterUnresolved {
		t.Fatalf("unresolved transition missing from output diff: %#v", diff.OutputChanges)
	}

	rootChanged := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "replacement"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "replacement", PlanNodeID: "p2", Column: "out"},
			{ID: "leaf", PlanNodeID: "p1", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "replacement", To: "leaf", SourceInputIndex: 0}},
	}
	rootDiff, err := DiffTableLineageGraphs(before, rootChanged)
	if err != nil {
		t.Fatal(err)
	}
	if len(rootDiff.OutputChanges) != 1 ||
		rootDiff.OutputChanges[0].BeforeRootID != "root" ||
		rootDiff.OutputChanges[0].AfterRootID != "replacement" ||
		rootDiff.OutputChanges[0].ChangeKind != "changed" {
		t.Fatalf("root replacement not reported: %#v", rootDiff.OutputChanges)
	}
}

func TestDiffTableLineageGraphsIsDeterministicAcrossRepeatedRuns(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out"},
			{ID: "z", PlanNodeID: "pz", Column: "z", Terminal: true},
			{ID: "a", PlanNodeID: "pa", Column: "a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "z", SourceInputIndex: 1},
			{From: "root", To: "a", SourceInputIndex: 0},
		},
	}
	after := cloneTableLineageGraph(before)
	after.Edges = append(after.Edges, ColumnLineageGraphEdge{
		From: "root", To: "new", SourceInputIndex: 2,
	})
	after.Nodes = append(after.Nodes, ColumnLineageGraphNode{
		ID: "new", PlanNodeID: "pn", Column: "new", Terminal: true,
	})
	first, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		gotDiff, err := DiffTableLineageGraphs(before, after)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(gotDiff)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("diff JSON changed on iteration %d:\n got %s\nwant %s", i, got, want)
		}
	}
}


func TestDiffTableLineageGraphsPreservesLexicalEdgeOrder(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Column: "out"},
			{ID: "a", PlanNodeID: "pa", Column: "a", Terminal: true},
			{ID: "z", PlanNodeID: "pz", Column: "z", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "z", SourceInputIndex: 0},
			{From: "root", To: "a", SourceInputIndex: 0},
		},
	}
	after := TableLineageGraph{
		Roots: before.Roots,
		Nodes: append(append([]ColumnLineageGraphNode(nil), before.Nodes...),
			ColumnLineageGraphNode{ID: "y", PlanNodeID: "py", Column: "y", Terminal: true},
			ColumnLineageGraphNode{ID: "b", PlanNodeID: "pb", Column: "b", Terminal: true},
		),
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "y", SourceInputIndex: 0},
			{From: "root", To: "b", SourceInputIndex: 0},
			{From: "root", To: "z", SourceInputIndex: 0},
			{From: "root", To: "a", SourceInputIndex: 0},
		},
	}
	diff, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.AddedEdges) != 2 || diff.AddedEdges[0].To != "b" || diff.AddedEdges[1].To != "y" {
		t.Fatalf("added edges are not in lexical order: %#v", diff.AddedEdges)
	}
}


func TestDiffTableLineageGraphIndexesMatchesGraphDiffAndReusesSnapshots(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Scan", Column: "value", Terminal: true, SourcePath: []string{"input", "value"}},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source", SourceInputIndex: 0, SourcePath: []string{"nested"}}},
	}
	after := cloneTableLineageGraph(before)
	after.Nodes[1].Operation = "Filter"
	after.Nodes[1].SourcePath[0] = "updated"
	after.Edges[0].SourcePath = []string{"updated", "nested"}

	beforeIndex, err := NewTableLineageGraphIndex(before)
	if err != nil {
		t.Fatal(err)
	}
	afterIndex, err := NewTableLineageGraphIndex(after)
	if err != nil {
		t.Fatal(err)
	}
	want, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DiffTableLineageGraphIndexes(beforeIndex, afterIndex)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("indexed diff differs from graph diff:\n got %s\nwant %s", gotJSON, wantJSON)
	}

	// The index owns an immutable snapshot; subsequent mutations of the
	// original input graphs cannot change repeated indexed diff results.
	before.Nodes[1].Column = "mutated-before"
	after.Nodes[1].Column = "mutated-after"
	repeated, err := DiffTableLineageGraphIndexes(beforeIndex, afterIndex)
	if err != nil {
		t.Fatal(err)
	}
	repeatedJSON, err := json.Marshal(repeated)
	if err != nil {
		t.Fatal(err)
	}
	if string(repeatedJSON) != string(wantJSON) {
		t.Fatalf("indexed diff changed after input mutation:\n got %s\nwant %s", repeatedJSON, wantJSON)
	}
}

func TestDiffTableLineageGraphIndexesRejectsNil(t *testing.T) {
	if _, err := DiffTableLineageGraphIndexes(nil, nil); err == nil {
		t.Fatal("expected nil index error")
	}
	if _, err := DiffTableLineageGraphIndexes(&TableLineageGraphIndex{}, &TableLineageGraphIndex{}); err == nil {
		t.Fatal("expected uninitialized index error")
	}
}


func TestTableLineageGraphIndexApplyChangesCreatesDetachedVersion(t *testing.T) {
	base := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "old", PlanNodeID: "p1", Operation: "Scan", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "old", SourceInputIndex: 0}},
	}
	index, err := NewTableLineageGraphIndex(base)
	if err != nil { t.Fatal(err) }
	roots := []TableLineageRoot{{OutputName: "out", NodeID: "root"}}
	updatedRoot := ColumnLineageGraphNode{ID: "root", PlanNodeID: "p0", Operation: "Filter", Column: "out"}
	changes := TableLineageGraphChangeSet{
		UpdatedNodes: []ColumnLineageGraphNode{updatedRoot},
		RemovedNodeIDs: []string{"old"},
		AddedNodes: []ColumnLineageGraphNode{
			{ID: "new", PlanNodeID: "p2", Operation: "Scan", Column: "new", Terminal: true, SourcePath: []string{"input", "new"}},
		},
		AddedEdges: []ColumnLineageGraphEdge{
			{From: "root", To: "new", SourceInputIndex: 1, SourcePath: []string{"nested"}},
		},
		Roots: &roots,
	}
	next, err := index.ApplyChanges(changes)
	if err != nil { t.Fatal(err) }
	got := next.Graph()
	if len(got.Nodes) != 2 || got.Nodes[0].Operation != "Filter" || got.Nodes[1].ID != "new" {
		t.Fatalf("unexpected updated nodes: %#v", got.Nodes)
	}
	if len(got.Edges) != 1 || got.Edges[0].To != "new" {
		t.Fatalf("unexpected updated edges: %#v", got.Edges)
	}
	if len(got.Roots) != 1 || got.Roots[0].NodeID != "root" {
		t.Fatalf("unexpected roots: %#v", got.Roots)
	}
	// The previous index remains an immutable version.
	if old := index.Graph(); len(old.Nodes) != 2 || old.Nodes[1].ID != "old" || old.Nodes[0].Operation != "Project" {
		t.Fatalf("base index was mutated: %#v", old)
	}
	// Mutating caller-owned change-set slices cannot mutate the new version.
	changes.AddedNodes[0].SourcePath[0] = "mutated"
	changes.AddedEdges[0].SourcePath[0] = "mutated"
	roots[0].OutputName = "mutated"
	detached := next.Graph()
	if detached.Nodes[1].SourcePath[0] != "input" || detached.Edges[0].SourcePath[0] != "nested" || detached.Roots[0].OutputName != "out" {
		t.Fatalf("new index retained change-set aliases: %#v", detached)
	}
}

func TestTableLineageGraphIndexApplyChangesRejectsInvalidPatchAtomically(t *testing.T) {
	base := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Scan", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source", SourceInputIndex: 0}},
	}
	index, err := NewTableLineageGraphIndex(base)
	if err != nil { t.Fatal(err) }
	// A query index tolerates unreachable nodes because patches append them, so
	// atomicity is exercised with a patch that corrupts structural integrity.
	_, err = index.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "root", To: "missing", SourceInputIndex: 0}},
	})
	if err == nil { t.Fatal("expected invalid-patch validation error") }
	if got := index.Graph(); !reflect.DeepEqual(got, base) {
		t.Fatalf("failed patch mutated base index:\n got %#v\nwant %#v", got, base)
	}
	if _, err := index.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"missing"}}); err == nil {
		t.Fatal("expected unknown-node removal error")
	}
	if _, err := (*TableLineageGraphIndex)(nil).ApplyChanges(TableLineageGraphChangeSet{}); err == nil {
		t.Fatal("expected nil-index error")
	}
}


func TestTableLineageGraphIndexApplyChangesRemovesOnlySelectedEdge(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Transform", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Operation: "Scan", Column: "right", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left", SourceInputIndex: 0},
			{From: "root", To: "right", SourceInputIndex: 1},
			{From: "left", To: "right", SourceInputIndex: 0},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := index.ApplyChanges(TableLineageGraphChangeSet{
		RemovedEdges: []ColumnLineageGraphEdge{{From: "root", To: "right", SourceInputIndex: 1}},
	})
	if err != nil { t.Fatal(err) }
	got := next.Graph()
	if len(got.Edges) != 2 || got.Edges[0].To != "left" || got.Edges[1].From != "left" {
		t.Fatalf("unexpected edges after targeted removal: %#v", got.Edges)
	}
	if _, err := index.ApplyChanges(TableLineageGraphChangeSet{
		RemovedEdges: []ColumnLineageGraphEdge{{From: "missing", To: "edge", SourceInputIndex: 0}},
	}); err == nil {
		t.Fatal("expected unknown-edge removal error")
	}
}


func TestTableLineageGraphIndexApplyMetadataPatchMatchesFullRebuild(t *testing.T) {
	base := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "value"},
			{ID: "source", PlanNodeID: "p2", Operation: "Scan", Column: "input", Terminal: true, SourcePath: []string{"input", "old"}},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "middle", SourceInputIndex: 0},
			{From: "middle", To: "source", SourceInputIndex: 1, SourcePath: []string{"nested"}},
		},
	}
	index, err := NewTableLineageGraphIndex(base)
	if err != nil { t.Fatal(err) }
	updated := base.Nodes[2]
	updated.Operation = "ExternalScan"
	updated.SourcePath = []string{"input", "new"}
	next, err := index.ApplyChanges(TableLineageGraphChangeSet{UpdatedNodes: []ColumnLineageGraphNode{updated}})
	if err != nil { t.Fatal(err) }

	wantGraph := cloneTableLineageGraph(base)
	wantGraph.Nodes[2] = cloneColumnLineageGraphNode(updated)
	full, err := NewTableLineageGraphIndex(wantGraph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) {
		t.Fatalf("metadata patch graph differs from full rebuild:\n got %#v\nwant %#v", next.Graph(), full.Graph())
	}
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("metadata patch dependency matrix differs from full rebuild:\n got %#v\nwant %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if !reflect.DeepEqual(next.topological, index.topological) ||
		!reflect.DeepEqual(next.positions, index.positions) ||
		!reflect.DeepEqual(next.forward, index.forward) ||
		!reflect.DeepEqual(next.reverse, index.reverse) {
		t.Fatal("metadata-only patch changed connectivity-derived indexes")
	}
	if got := index.Graph().Nodes[2]; got.Operation != "Scan" || !reflect.DeepEqual(got.SourcePath, []string{"input", "old"}) {
		t.Fatalf("base index changed after metadata patch: %#v", got)
	}
}


func TestTableLineageGraphIndexMetadataPatchRecomputesOnlyAffectedRootRows(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "out_c", NodeID: "root_c"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p_a", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p_b", Operation: "Project", Column: "out_b"},
			{ID: "root_c", PlanNodeID: "p_c", Operation: "Project", Column: "out_c"},
			{ID: "shared", PlanNodeID: "p_shared", Operation: "Join", Column: "value"},
			{ID: "source", PlanNodeID: "p_source", Operation: "Scan", Column: "input", Terminal: true, SourcePath: []string{"old"}},
			{ID: "isolated", PlanNodeID: "p_isolated", Operation: "Scan", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "shared"},
			{From: "root_b", To: "shared"},
			{From: "shared", To: "source", SourcePath: []string{"nested"}},
			{From: "root_c", To: "isolated"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	oldRows := make([]TableColumnDependency, len(base.dependencyMatrix))
	for position, row := range base.dependencyMatrix { oldRows[position] = cloneTableColumnDependency(row) }

	updated := graph.Nodes[4]
	updated.Operation = "ExternalScan"
	updated.SourcePath = []string{"new", "source"}
	updated.Unresolved = true
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{UpdatedNodes: []ColumnLineageGraphNode{updated}})
	if err != nil { t.Fatal(err) }

	expectedGraph := cloneTableLineageGraph(graph)
	expectedGraph.Nodes[4] = cloneColumnLineageGraphNode(updated)
	full, err := NewTableLineageGraphIndex(expectedGraph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("incremental rows differ from full rebuild:\n got %#v\nwant %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if len(next.dependencyMatrix) != 3 { t.Fatalf("got %d rows, want 3", len(next.dependencyMatrix)) }
	if next.dependencyMatrix[0].OutputName != "out_a" || next.dependencyMatrix[1].OutputName != "out_b" || next.dependencyMatrix[2].OutputName != "out_c" {
		t.Fatalf("output row order changed: %#v", next.dependencyMatrix)
	}
	for _, position := range []int{0, 1} {
		row := next.dependencyMatrix[position]
		if !row.Unresolved || len(row.SourceReferences) != 1 ||
			!reflect.DeepEqual(row.SourceReferences[0].Path, []string{"nested"}) ||
			row.SourceReferences[0].Operation != "ExternalScan" {
			t.Fatalf("affected row %q was not refreshed: %#v", row.OutputName, row)
		}
	}
	if !reflect.DeepEqual(next.dependencyMatrix[2], oldRows[2]) {
		t.Fatalf("unaffected output row changed: got %#v want %#v", next.dependencyMatrix[2], oldRows[2])
	}
	if len(base.dependencyMatrix[0].SourceReferences) != 1 ||
		base.dependencyMatrix[0].SourceReferences[0].Operation != "Scan" ||
		!reflect.DeepEqual(base.dependencyMatrix[0].SourceReferences[0].Path, []string{"nested"}) {
		t.Fatalf("base dependency rows changed: %#v", base.dependencyMatrix[0])
	}
}


func TestTableLineageGraphIndexRandomizedMetadataPatchSequencesMatchRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(613))
	graph := TableLineageGraph{}
	for root := 0; root < 12; root++ {
		id := fmt.Sprintf("root-%02d", root)
		graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: fmt.Sprintf("out-%02d", root), NodeID: id})
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Project", Column: fmt.Sprintf("out_col_%02d", root)})
	}
	for mid := 0; mid < 20; mid++ {
		id := fmt.Sprintf("mid-%02d", mid)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Transform", Column: fmt.Sprintf("mid_col_%02d", mid)})
	}
	for source := 0; source < 8; source++ {
		id := fmt.Sprintf("source-%02d", source)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Scan", Column: fmt.Sprintf("source_col_%02d", source), Terminal: true, SourcePath: []string{"table", fmt.Sprintf("field_%02d", source)}})
	}
	for root := 0; root < 12; root++ {
		for link := 0; link < 2; link++ {
			mid := rng.Intn(20)
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmt.Sprintf("root-%02d", root), To: fmt.Sprintf("mid-%02d", mid), SourceInputIndex: link})
		}
	}
	for mid := 0; mid < 20; mid++ {
		for link := 0; link < 2; link++ {
			source := rng.Intn(8)
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmt.Sprintf("mid-%02d", mid), To: fmt.Sprintf("source-%02d", source), SourceInputIndex: link, SourcePath: []string{fmt.Sprintf("nested_%d", link)}})
		}
	}

	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	for iteration := 0; iteration < 60; iteration++ {
		current := index.Graph()
		updateCount := 1 + rng.Intn(4)
		updates := make([]ColumnLineageGraphNode, 0, updateCount)
		seen := make(map[int]struct{}, updateCount)
		for len(updates) < updateCount {
			position := rng.Intn(len(current.Nodes))
			if _, exists := seen[position]; exists { continue }
			seen[position] = struct{}{}
			node := cloneColumnLineageGraphNode(current.Nodes[position])
			switch rng.Intn(4) {
			case 0:
				node.Operation = fmt.Sprintf("Operation_%d_%d", iteration, position)
			case 1:
				node.Column = fmt.Sprintf("column_%d_%d", iteration, position)
			case 2:
				node.Unresolved = !node.Unresolved
			case 3:
				node.SourcePath = []string{"revision", fmt.Sprintf("%d", iteration), node.ID}
			}
			updates = append(updates, node)
			current.Nodes[position] = cloneColumnLineageGraphNode(node)
		}
		next, err := index.ApplyChanges(TableLineageGraphChangeSet{UpdatedNodes: updates})
		if err != nil { t.Fatalf("iteration %d ApplyChanges: %v", iteration, err) }
		full, err := NewTableLineageGraphIndex(current)
		if err != nil { t.Fatalf("iteration %d full rebuild: %v", iteration, err) }
		if !reflect.DeepEqual(next.Graph(), full.Graph()) {
			t.Fatalf("iteration %d graph mismatch", iteration)
		}
		if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("iteration %d dependency matrix mismatch:\n got %#v\nwant %#v", iteration, next.dependencyMatrix, full.dependencyMatrix)
		}
		index = next
	}
}


func TestTableLineageGraphIndexEdgeOnlyPatchUsesDetachedAdjacencyAndMatchesRebuild(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Transform", Column: "left"},
			{ID: "right", PlanNodeID: "p2", Operation: "Transform", Column: "right"},
			{ID: "source_a", PlanNodeID: "p3", Operation: "Scan", Column: "a", Terminal: true},
			{ID: "source_b", PlanNodeID: "p4", Operation: "Scan", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left"},
			{From: "left", To: "source_a", SourcePath: []string{"left_path"}},
			{From: "root", To: "right"},
			{From: "right", To: "source_b", SourcePath: []string{"old_path"}},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	removed := graph.Edges[3]
	added := ColumnLineageGraphEdge{From: "right", To: "source_a", SourcePath: []string{"new_path"}}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		RemovedEdges: []ColumnLineageGraphEdge{removed},
		AddedEdges: []ColumnLineageGraphEdge{added},
	})
	if err != nil { t.Fatal(err) }

	expected := cloneTableLineageGraph(graph)
	expected.Edges = append(expected.Edges[:3], cloneColumnLineageGraphEdge(added))
	full, err := NewTableLineageGraphIndex(expected)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) { t.Fatalf("graph mismatch:\n got %#v\nwant %#v", next.Graph(), full.Graph()) }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) { t.Fatalf("dependency matrix mismatch:\n got %#v\nwant %#v", next.dependencyMatrix, full.dependencyMatrix) }
	if !reflect.DeepEqual(next.topological, full.topological) { t.Fatalf("topological order mismatch: got %v want %v", next.topological, full.topological) }
	if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
		t.Fatalf("adjacency indexes differ from full rebuild")
	}
	if len(base.forward["right"]) != 1 || base.forward["right"][0].To != "source_b" {
		t.Fatalf("base forward adjacency mutated: %#v", base.forward["right"])
	}
	if len(base.reverse["source_b"]) != 1 || base.reverse["source_b"][0].From != "right" {
		t.Fatalf("base reverse adjacency mutated: %#v", base.reverse["source_b"])
	}
	added.SourcePath[0] = "caller_mutation"
	if next.forward["right"][0].SourcePath[0] != "new_path" {
		t.Fatalf("added edge aliases caller data: %#v", next.forward["right"][0])
	}
}

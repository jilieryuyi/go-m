package runtime

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestSourcesDependingOnOutputsWithOptionsRejectsInvalidLimits(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{})
	if err != nil {
		t.Fatalf("create empty index: %v", err)
	}
	for _, options := range []TableLineageOutputSourcesOptions{
		{},
		{MaxStates: 1, MaxPaths: 1},
		{MaxStates: 1, MaxPaths: 1, MaxPathSegments: 0},
		{MaxPaths: 1, MaxPathSegments: 1},
		{MaxStates: -1, MaxPaths: 1, MaxPathSegments: 1},
	} {
		if _, err := index.SourcesDependingOnOutputsWithOptions(nil, options); err == nil {
			t.Fatalf("expected invalid limits to fail: %#v", options)
		}
	}
	var nilIndex *TableLineageGraphIndex
	if _, err := nilIndex.SourcesDependingOnOutputsWithOptions(nil, DefaultTableLineageOutputSourcesOptions()); err == nil {
		t.Fatal("expected nil index to fail")
	}
}

func TestSourcesDependingOnOutputsWithOptionsBoundsStateExpansion(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p2", Operation: "Join", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left", SourcePath: []string{"left"}},
			{From: "root", To: "right", SourcePath: []string{"right"}},
			{From: "left", To: "source", SourcePath: []string{"value"}},
			{From: "right", To: "source", SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	_, err = index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		TableLineageOutputSourcesOptions{MaxStates: 2, MaxPaths: 10, MaxPathSegments: 10},
	)
	if err == nil || !strings.Contains(err.Error(), "maximum state count 2") {
		t.Fatalf("expected bounded state expansion error, got %v", err)
	}
}

func TestSourcesDependingOnOutputsWithOptionsBoundsDistinctSourcePaths(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p2", Operation: "Join", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left", SourcePath: []string{"left"}},
			{From: "root", To: "right", SourcePath: []string{"right"}},
			{From: "left", To: "source", SourcePath: []string{"value"}},
			{From: "right", To: "source", SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	_, err = index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		TableLineageOutputSourcesOptions{MaxStates: 10, MaxPaths: 1, MaxPathSegments: 10},
	)
	if err == nil || !strings.Contains(err.Error(), "maximum source path count 1") {
		t.Fatalf("expected bounded source path error, got %v", err)
	}
}

func TestSourcesDependingOnOutputsWithOptionsMatchesDefaultAndPreservesOrder(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p2", Operation: "Join", Column: "out"},
			{ID: "source-z", PlanNodeID: "p0", Operation: "Source", Column: "z", Terminal: true},
			{ID: "source-a", PlanNodeID: "p0", Operation: "Source", Column: "a", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "source-a"},
			{From: "root", To: "source-z"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	got, err := index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		DefaultTableLineageOutputSourcesOptions(),
	)
	if err != nil {
		t.Fatalf("bounded reverse query: %v", err)
	}
	if len(got) != 1 || len(got[0].Sources) != 2 {
		t.Fatalf("unexpected sources: %#v", got)
	}
	if got[0].Sources[0].NodeID != "source-z" || got[0].Sources[1].NodeID != "source-a" {
		t.Fatalf("source order = [%s, %s], want graph order [source-z, source-a]", got[0].Sources[0].NodeID, got[0].Sources[1].NodeID)
	}
}


func TestSourcesDependingOnOutputsWithOptionsPreservesEmptyPathSegments(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p1", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "source", SourcePath: []string{"", "field"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	got, err := index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		DefaultTableLineageOutputSourcesOptions(),
	)
	if err != nil {
		t.Fatalf("reverse query: %v", err)
	}
	want := []string{"", "field"}
	if len(got) != 1 || len(got[0].Sources) != 1 || !reflect.DeepEqual(got[0].Sources[0].Path, want) {
		t.Fatalf("source path = %#v, want %#v", got, want)
	}
}


func TestSourcesDependingOnOutputsWithOptionsBoundsInternedPathSegments(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p1", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "source", SourcePath: []string{"a", "b", "c"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	_, err = index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		TableLineageOutputSourcesOptions{MaxStates: 10, MaxPaths: 10, MaxPathSegments: 2},
	)
	if err == nil || !strings.Contains(err.Error(), "maximum interned path segment count 2") {
		t.Fatalf("expected interned path segment limit error, got %v", err)
	}
}


func TestSourcesDependingOnOutputsWithOptionsInternsSharedPrefixes(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p2", Operation: "Join", Column: "out"},
			{ID: "left", PlanNodeID: "p1", Operation: "Project", Column: "left"},
			{ID: "right", PlanNodeID: "p1", Operation: "Project", Column: "right"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "left", SourcePath: []string{"shared"}},
			{From: "root", To: "right", SourcePath: []string{"shared"}},
			{From: "left", To: "source", SourcePath: []string{"value"}},
			{From: "right", To: "source", SourcePath: []string{"value"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	got, err := index.SourcesDependingOnOutputsWithOptions(
		[]string{"out"},
		TableLineageOutputSourcesOptions{MaxStates: 10, MaxPaths: 10, MaxPathSegments: 2},
	)
	if err != nil {
		t.Fatalf("shared-prefix query should fit a two-segment intern budget: %v", err)
	}
	if len(got) != 1 || len(got[0].Sources) != 1 ||
		!reflect.DeepEqual(got[0].Sources[0].Path, []string{"shared", "value"}) {
		t.Fatalf("unexpected shared-prefix result: %#v", got)
	}
}


func TestSourcesDependingOnOutputsWithOptionsReusesWorkspaceWithoutCrossOutputState(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "first", NodeID: "first-root"},
			{OutputName: "second", NodeID: "second-root"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "first-root", PlanNodeID: "p1", Operation: "Project", Column: "first"},
			{ID: "second-root", PlanNodeID: "p1", Operation: "Project", Column: "second"},
			{ID: "first-source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
			{ID: "second-source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "first-root", To: "first-source", SourcePath: []string{"first"}},
			{From: "second-root", To: "second-source", SourcePath: []string{"second"}},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}
	got, err := index.SourcesDependingOnOutputsWithOptions(
		[]string{"first", "second"},
		TableLineageOutputSourcesOptions{MaxStates: 10, MaxPaths: 10, MaxPathSegments: 1},
	)
	if err != nil {
		t.Fatalf("multi-output query: %v", err)
	}
	if len(got) != 2 || len(got[0].Sources) != 1 || len(got[1].Sources) != 1 {
		t.Fatalf("unexpected output groups: %#v", got)
	}
	if !reflect.DeepEqual(got[0].Sources[0].Path, []string{"first"}) ||
		!reflect.DeepEqual(got[1].Sources[0].Path, []string{"second"}) {
		t.Fatalf("workspace state leaked across outputs: %#v", got)
	}
	got[0].Sources[0].Path[0] = "mutated"
	if got[1].Sources[0].Path[0] != "second" {
		t.Fatalf("output result slices alias each other: %#v", got)
	}
}


func BenchmarkSourcesDependingOnOutputsWithOptionsManyRoots(b *testing.B) {
	const rootCount = 256
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+1),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount),
	}
	outputNames := make([]string, rootCount)
	for n := 0; n < rootCount; n++ {
		rootID := fmt.Sprintf("root-%03d", n)
		outputName := fmt.Sprintf("output-%03d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: outputName, NodeID: rootID}
		outputNames[n] = outputName
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
			ID: rootID, PlanNodeID: "projection", Operation: "Project", Column: outputName,
		})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
			From: rootID, To: "shared-source", SourcePath: []string{"record", "value"},
		})
	}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
		ID: "shared-source", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true,
	})
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatalf("create multi-root graph index: %v", err)
	}
	options := DefaultTableLineageOutputSourcesOptions()
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.SourcesDependingOnOutputsWithOptions(outputNames, options); err != nil {
			b.Fatal(err)
		}
	}
}


type cancelAfterErrContext struct {
	context.Context
	cancel   context.CancelFunc
	checks   int
	cancelAt int
}

func (c *cancelAfterErrContext) Err() error {
	c.checks++
	if c.checks >= c.cancelAt {
		c.cancel()
	}
	return c.Context.Err()
}

func TestSourcesDependingOnOutputsWithContextHonorsCancellation(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p2", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Project", Column: "middle"},
			{ID: "source", PlanNodeID: "p0", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "middle"},
			{From: "middle", To: "source"},
		},
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create index: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := index.SourcesDependingOnOutputsWithContext(cancelled, []string{"out"}); err != context.Canceled {
		t.Fatalf("pre-cancelled query error = %v, want context.Canceled", err)
	}
	if _, err := index.SourcesDependingOnOutputsWithContextAndOptions(nil, []string{"out"}, DefaultTableLineageOutputSourcesOptions()); err == nil {
		t.Fatal("nil context should be rejected")
	}

	// The query starts successfully, then cancellation is observed from inside
	// the BFS loop rather than only at method entry.
	progressiveContext, cancelProgressive := context.WithCancel(context.Background())
	progressive := &cancelAfterErrContext{
		Context:  progressiveContext,
		cancel:   cancelProgressive,
		cancelAt: 4,
	}
	if _, err := index.SourcesDependingOnOutputsWithContext(progressive, []string{"out"}); err != context.Canceled {
		t.Fatalf("in-traversal cancellation error = %v, want context.Canceled", err)
	}
	if progressive.checks < progressive.cancelAt {
		t.Fatalf("context was checked only %d times", progressive.checks)
	}

	got, err := index.SourcesDependingOnOutputsWithContext(context.Background(), []string{"out"})
	if err != nil {
		t.Fatalf("uncancelled context query: %v", err)
	}
	if len(got) != 1 || len(got[0].Sources) != 1 || got[0].Sources[0].NodeID != "source" {
		t.Fatalf("unexpected context query result: %#v", got)
	}
}
func TestWalkLineageStatesKeepsPayloadInStateIdentity(t *testing.T) {
	type stateKey struct { position, pathID int }
	adjacency := map[int][]struct{ position, pathID int }{
		0: {{position: 1, pathID: 11}, {position: 1, pathID: 22}},
		1: {{position: 2, pathID: 33}},
		2: {{position: 0, pathID: 0}},
	}
	var visited []stateKey
	err := walkLineageStates(context.Background(), 0, 0, 8,
		func(position, pathID int) stateKey { return stateKey{position: position, pathID: pathID} },
		func(position, pathID int) error { visited = append(visited, stateKey{position: position, pathID: pathID}); return nil },
		func(position, _ int, enqueue *lineageStateEnqueuer[int, stateKey]) error {
			for _, next := range adjacency[position] { if err := enqueue.enqueue(next.position, next.pathID); err != nil { return err } }
			return nil
		},
		nil,
	)
	if err != nil { t.Fatalf("walk lineage states: %v", err) }
	if !reflect.DeepEqual(visited, []stateKey{{0, 0}, {1, 11}, {1, 22}, {2, 33}}) {
		t.Fatalf("visited states = %#v", visited)
	}
}

func TestWalkLineageStatesEnforcesStateBudget(t *testing.T) {
	err := walkLineageStates(context.Background(), 0, 0, 1,
		func(position, payload int) int { return position*10 + payload },
		nil,
		func(_ int, _ int, enqueue *lineageStateEnqueuer[int, int]) error { return enqueue.enqueue(1, 0) },
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "maximum state count 1") {
		t.Fatalf("state budget error = %v, want maximum state count error", err)
	}
}


func TestWalkLineageStatesReusesWorkspaceWithoutLeakingVisitedStates(t *testing.T) {
	workspace := &lineageTraversalWorkspace[int, int]{}
	visitCount := 0
	for run := 0; run < 2; run++ {
		err := walkLineageStates(context.Background(), 0, 0, 2,
			func(position, payload int) int { return position*10 + payload },
			func(int, int) error { visitCount++; return nil },
			func(position, _ int, enqueue *lineageStateEnqueuer[int, stateKey]) error {
				if position == 0 { return enqueue.enqueue(1, 0) }
				return nil
			},
			workspace,
		)
		if err != nil { t.Fatalf("workspace run %d: %v", run, err) }
	}
	if visitCount != 4 { t.Fatalf("visited %d states across two runs, want 4", visitCount) }
	if len(workspace.visited) != 2 || len(workspace.queue) != 2 {
		t.Fatalf("workspace retained unexpected state: visited=%d queue=%d", len(workspace.visited), len(workspace.queue))
	}
}

func BenchmarkSourcesDependingOnOutputsWithOptionsPathHeavy(b *testing.B) {
	const rootCount = 32
	const diamondCount = 6
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, rootCount),
		Nodes: make([]ColumnLineageGraphNode, 0, rootCount+1+diamondCount*3),
		Edges: make([]ColumnLineageGraphEdge, 0, rootCount+diamondCount*4),
	}
	outputNames := make([]string, rootCount)
	for n := 0; n < rootCount; n++ {
		rootID := fmt.Sprintf("path-root-%03d", n)
		outputName := fmt.Sprintf("path-output-%03d", n)
		graph.Roots[n] = TableLineageRoot{OutputName: outputName, NodeID: rootID}
		outputNames[n] = outputName
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: rootID, PlanNodeID: "projection", Operation: "Project", Column: outputName})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: rootID, To: "diamond-entry", SourcePath: []string{"output", outputName}})
	}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: "diamond-entry", PlanNodeID: "entry", Operation: "Project", Column: "entry"})
	current := "diamond-entry"
	for level := 0; level < diamondCount; level++ {
		left := fmt.Sprintf("diamond-%d-left", level)
		right := fmt.Sprintf("diamond-%d-right", level)
		merge := fmt.Sprintf("diamond-%d-merge", level)
		graph.Nodes = append(graph.Nodes,
			ColumnLineageGraphNode{ID: left, PlanNodeID: left, Operation: "Project", Column: "left"},
			ColumnLineageGraphNode{ID: right, PlanNodeID: right, Operation: "Project", Column: "right"},
			ColumnLineageGraphNode{ID: merge, PlanNodeID: merge, Operation: "Project", Column: "merge"},
		)
		graph.Edges = append(graph.Edges,
			ColumnLineageGraphEdge{From: current, To: left, SourcePath: []string{fmt.Sprintf("left-%d", level)}},
			ColumnLineageGraphEdge{From: current, To: right, SourcePath: []string{fmt.Sprintf("right-%d", level)}},
			ColumnLineageGraphEdge{From: left, To: merge, SourcePath: []string{"value"}},
			ColumnLineageGraphEdge{From: right, To: merge, SourcePath: []string{"value"}},
		)
		current = merge
	}
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: "path-terminal", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true})
	graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: current, To: "path-terminal", SourcePath: []string{"value"}})
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { b.Fatalf("create path-heavy index: %v", err) }
	options := DefaultTableLineageOutputSourcesOptions()
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.SourcesDependingOnOutputsWithOptions(outputNames, options); err != nil { b.Fatal(err) }
	}
}


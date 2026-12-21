package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func referenceTableColumnDependencyRows(
	roots []TableLineageRoot,
	byID map[string]ColumnLineageGraphNode,
	adj map[string][]ColumnLineageGraphEdge,
) []TableColumnDependency {
	result := make([]TableColumnDependency, 0, len(roots))
	type state struct { nodeID string; path []string }
	for _, root := range roots {
		row := TableColumnDependency{OutputName: root.OutputName}
		seenSources, seenReferences, visited := map[string]bool{}, map[string]bool{}, map[string]bool{}
		queue := []state{{nodeID: root.NodeID}}
		for len(queue) > 0 {
			current := queue[0]
			queue = queue[1:]
			key := current.nodeID + "\x00" + fmt.Sprintf("%q", current.path)
			if visited[key] { continue }
			visited[key] = true
			node, ok := byID[current.nodeID]
			if !ok { continue }
			if node.Unresolved { row.Unresolved = true }
			if node.Terminal {
				if !seenSources[node.Column] { seenSources[node.Column] = true; row.SourceColumns = append(row.SourceColumns, node.Column) }
				path := current.path
				if len(path) == 0 && len(node.SourcePath) > 0 { path = node.SourcePath }
				source := TableColumnDependencySource{NodeID:node.ID, PlanNodeID:node.PlanNodeID, Operation:node.Operation, ColumnName:node.Column, Path:append([]string(nil), path...)}
				identity := lineageDependencyIdentity(source)
				if !seenReferences[identity] { seenReferences[identity] = true; row.SourceReferences = append(row.SourceReferences, source) }
			}
			for _, edge := range adj[current.nodeID] {
				nextPath := current.path
				if len(edge.SourcePath) > 0 { nextPath = append(append([]string(nil), current.path...), edge.SourcePath...) }
				queue = append(queue, state{nodeID:edge.To, path:nextPath})
			}
		}
		result = append(result, row)
	}
	return result
}

func TestBuildTableColumnDependencyRowsWorkspaceMatchesReference(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName:"outA",NodeID:"outA"},{OutputName:"outB",NodeID:"outB"}},
		Nodes: []ColumnLineageGraphNode{
			{ID:"outA",PlanNodeID:"pA",Operation:"Project",Column:"outA"},
			{ID:"outB",PlanNodeID:"pB",Operation:"Project",Column:"outB"},
			{ID:"branch",PlanNodeID:"pC",Operation:"Project",Column:"branch"},
			{ID:"shared",PlanNodeID:"pD",Operation:"Project",Column:"shared"},
			{ID:"source",PlanNodeID:"pE",Operation:"Source",Column:"id",Terminal:true,SourcePath:[]string{"fallback"}},
			{ID:"missing",PlanNodeID:"pF",Operation:"Join",Column:"missing",Unresolved:true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From:"outA",To:"shared",SourcePath:[]string{"left"}},
			{From:"outA",To:"branch"},
			{From:"branch",To:"shared",SourcePath:[]string{"right"}},
			{From:"outB",To:"shared",SourcePath:[]string{"other"}},
			{From:"shared",To:"source"},
			{From:"outB",To:"missing"},
		},
	}
	if err := graph.Validate(); err != nil { t.Fatal(err) }
	byID := make(map[string]ColumnLineageGraphNode,len(graph.Nodes))
	adj := make(map[string][]ColumnLineageGraphEdge,len(graph.Nodes))
	for _, node := range graph.Nodes { byID[node.ID] = node }
	for _, edge := range graph.Edges { adj[edge.From] = append(adj[edge.From],edge) }
	want := referenceTableColumnDependencyRows(graph.Roots,byID,adj)
	workspace := &tableColumnDependencyWorkspace{}
	got := buildTableColumnDependencyRowsWithWorkspace(graph.Roots,byID,adj,workspace)
	if !reflect.DeepEqual(got,want) { t.Fatalf("workspace result differs from reference:\ngot: %#v\nwant:%#v",got,want) }
	if len(got[0].SourceReferences) != 2 { t.Fatalf("outA should preserve both distinct source paths, got %#v",got[0].SourceReferences) }
	if !got[1].Unresolved { t.Fatal("outB should retain unresolved dependency state") }
	if len(workspace.queue)==0 { t.Fatal("workspace should retain reusable queue capacity") }
	if len(workspace.visited)==0 { t.Fatal("workspace should retain reusable map capacity") }
}

func TestBuildTableColumnDependencyRowsWorkspaceCanBeReused(t *testing.T) {
	byID := map[string]ColumnLineageGraphNode{
		"out":{ID:"out",PlanNodeID:"p0",Column:"out"},
		"source":{ID:"source",PlanNodeID:"p1",Column:"id",Terminal:true},
	}
	adj := map[string][]ColumnLineageGraphEdge{"out":{{From:"out",To:"source"}}}
	workspace := &tableColumnDependencyWorkspace{}
	first := buildTableColumnDependencyRowsWithWorkspace([]TableLineageRoot{{OutputName:"out",NodeID:"out"}},byID,adj,workspace)
	second := buildTableColumnDependencyRowsWithWorkspace([]TableLineageRoot{{OutputName:"out",NodeID:"out"}},byID,adj,workspace)
	if !reflect.DeepEqual(first,second) { t.Fatalf("workspace reuse changed output: %#v != %#v",first,second) }
}


func TestTableColumnDependencyWorkspaceGenerationRollover(t *testing.T) {
	workspace := &tableColumnDependencyWorkspace{
		queue: []tableColumnDependencyState{{nodeIndex: 0}},
		visited: map[tableColumnDependencyVisitKey]uint64{
			{nodeIndex: 0, pathID: 0}: 7,
		},
		seenSources: map[uint32]uint64{0: 7},
		seenReferences: map[tableColumnDependencyReferenceKey]uint64{{planNodeID: "stale", columnName: "stale", pathID: 7}: 7},
		generation: ^uint64(0),
	}
	workspace.reset()
	if workspace.generation != 1 {
		t.Fatalf("generation after rollover = %d, want 1", workspace.generation)
	}
	if len(workspace.queue) != 0 || len(workspace.visited) != 0 ||
		len(workspace.seenSources) != 0 || len(workspace.seenReferences) != 0 {
		t.Fatalf("stale workspace state survived rollover: %#v", workspace)
	}
}


func TestTableColumnDependencyWorkspaceInternsStructuredPaths(t *testing.T) {
	workspace := &tableColumnDependencyWorkspace{
		pathIndex: make(map[tableColumnDependencyPathKey]uint32),
	}
	first := workspace.appendPath(0, []string{"input", "nested"})
	second := workspace.appendPath(0, []string{"input", "nested"})
	if first == 0 || first != second {
		t.Fatalf("identical paths should share a non-zero ID: first=%d second=%d", first, second)
	}
	third := workspace.appendPath(0, []string{"other", "nested"})
	if third == first {
		t.Fatal("different paths must have different IDs")
	}
	want := []string{"input", "nested"}
	if got := workspace.materializePath(first); !reflect.DeepEqual(got, want) {
		t.Fatalf("materialized path = %#v, want %#v", got, want)
	}
	if got := workspace.materializePath(0); got != nil {
		t.Fatalf("empty path should materialize as nil, got %#v", got)
	}
}

func TestBuildTableColumnDependencyRowsStructuredPathParity(t *testing.T) {
	roots := []TableLineageRoot{{OutputName: "out", NodeID: "out"}}
	byID := map[string]ColumnLineageGraphNode{
		"out": {ID: "out", PlanNodeID: "p0", Column: "out"},
		"source": {ID: "source", PlanNodeID: "p1", Column: "id", Terminal: true},
	}
	adj := map[string][]ColumnLineageGraphEdge{
		"out": {{From: "out", To: "source", SourcePath: []string{"record", "customer"}}},
	}
	want := referenceTableColumnDependencyRows(roots, byID, adj)
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("structured path traversal differs from reference:\ngot: %#v\nwant: %#v", got, want)
	}
	if gotPath := got[0].SourceReferences[0].Path; !reflect.DeepEqual(gotPath, []string{"record", "customer"}) {
		t.Fatalf("source path = %#v", gotPath)
	}
}


func TestBuildTableColumnDependencyRowsStructuredPathsRandomDAGParity(t *testing.T) {
	for seed := int64(1); seed <= 40; seed++ {
		random := rand.New(rand.NewSource(seed))
		const nodeCount = 24
		byID := make(map[string]ColumnLineageGraphNode, nodeCount)
		adj := make(map[string][]ColumnLineageGraphEdge, nodeCount)
		for i := 0; i < nodeCount; i++ {
			id := fmt.Sprintf("n%02d", i)
			node := ColumnLineageGraphNode{
				ID: id, PlanNodeID: fmt.Sprintf("plan-%02d", i),
				Operation: "Transform", Column: fmt.Sprintf("column-%02d", i),
			}
			if i >= 17 || random.Intn(5) == 0 {
				node.Terminal = true
				node.Operation = "Source"
				node.Column = fmt.Sprintf("source-%d", random.Intn(7))
				if random.Intn(3) == 0 {
					node.SourcePath = []string{"fallback", fmt.Sprintf("field-%d", i)}
				}
			} else if random.Intn(9) == 0 {
				node.Unresolved = true
			}
			byID[id] = node
		}
		// Edges only point toward larger node indexes, producing a DAG with
		// converging paths, repeated segments, and occasional empty edge paths.
		for i := 0; i < nodeCount-1; i++ {
			from := fmt.Sprintf("n%02d", i)
			if byID[from].Terminal || byID[from].Unresolved {
				continue
			}
			for j := i + 1; j < nodeCount; j++ {
				if random.Intn(7) != 0 {
					continue
				}
				to := fmt.Sprintf("n%02d", j)
				segments := make([]string, random.Intn(3))
				for k := range segments {
					segments[k] = fmt.Sprintf("field-%d", random.Intn(5))
				}
				adj[from] = append(adj[from], ColumnLineageGraphEdge{
					From: from, To: to, SourcePath: segments,
				})
			}
		}
		roots := make([]TableLineageRoot, 0, 5)
		for i := 0; i < 5; i++ {
			id := fmt.Sprintf("n%02d", i)
			roots = append(roots, TableLineageRoot{OutputName: "out-" + id, NodeID: id})
		}
		want := referenceTableColumnDependencyRows(roots, byID, adj)
		workspace := &tableColumnDependencyWorkspace{}
		got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, workspace)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: structured-path traversal differs from reference\ngot: %#v\nwant: %#v", seed, got, want)
		}
	}
}

func TestTableColumnDependencyWorkspaceReuseAcrossDifferentBatches(t *testing.T) {
	workspace := &tableColumnDependencyWorkspace{}
	firstNodes := map[string]ColumnLineageGraphNode{
		"out-a": {ID: "out-a", Column: "out-a"},
		"src-a": {ID: "src-a", Column: "a", Terminal: true},
	}
	firstEdges := map[string][]ColumnLineageGraphEdge{
		"out-a": {{From: "out-a", To: "src-a", SourcePath: []string{"first", "value"}}},
	}
	firstRoots := []TableLineageRoot{{OutputName: "a", NodeID: "out-a"}}
	first := buildTableColumnDependencyRowsWithWorkspace(firstRoots, firstNodes, firstEdges, workspace)

	secondNodes := map[string]ColumnLineageGraphNode{
		"out-b": {ID: "out-b", Column: "out-b"},
		"src-b": {ID: "src-b", Column: "b", Terminal: true},
	}
	secondEdges := map[string][]ColumnLineageGraphEdge{
		"out-b": {{From: "out-b", To: "src-b", SourcePath: []string{"second", "value"}}},
	}
	secondRoots := []TableLineageRoot{{OutputName: "b", NodeID: "out-b"}}
	got := buildTableColumnDependencyRowsWithWorkspace(secondRoots, secondNodes, secondEdges, workspace)
	want := referenceTableColumnDependencyRows(secondRoots, secondNodes, secondEdges)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reused workspace retained stale path state\ngot: %#v\nwant: %#v", got, want)
	}
	if reflect.DeepEqual(first, got) {
		t.Fatalf("different batches unexpectedly produced identical rows: %#v", got)
	}
}


func TestTableColumnDependencyDenseIndexPreservesLookupKeysAndEdgeOrder(t *testing.T) {
	roots := []TableLineageRoot{{OutputName: "out", NodeID: "root-key"}}
	byID := map[string]ColumnLineageGraphNode{
		"root-key": {ID: "root-record-id", PlanNodeID: "p0", Operation: "Project", Column: "out"},
		"first-key": {ID: "first-record-id", PlanNodeID: "p1", Operation: "Source", Column: "first", Terminal: true},
		"second-key": {ID: "second-record-id", PlanNodeID: "p2", Operation: "Source", Column: "second", Terminal: true},
	}
	adj := map[string][]ColumnLineageGraphEdge{
		"root-key": {
			{From: "root-key", To: "second-key", SourcePath: []string{"second"}},
			{From: "root-key", To: "missing-key", SourcePath: []string{"missing"}},
			{From: "root-key", To: "first-key", SourcePath: []string{"first"}},
		},
	}
	want := referenceTableColumnDependencyRows(roots, byID, adj)
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dense index changed map-key lookup or edge ordering\ngot: %#v\nwant: %#v", got, want)
	}
	if !reflect.DeepEqual(got[0].SourceColumns, []string{"second", "first"}) {
		t.Fatalf("source discovery order changed: %#v", got[0].SourceColumns)
	}
	if got[0].SourceReferences[0].NodeID != "second-record-id" {
		t.Fatalf("emitted node identity should come from node record, got %#v", got[0].SourceReferences[0])
	}
}


func TestTableColumnDependencyDenseIndexHighFanoutSharedDAGParity(t *testing.T) {
	const rootsCount = 32
	const branchCount = 48
	byID := make(map[string]ColumnLineageGraphNode, rootsCount+branchCount+2)
	adj := make(map[string][]ColumnLineageGraphEdge, rootsCount+branchCount)
	roots := make([]TableLineageRoot, rootsCount)
	for i := 0; i < rootsCount; i++ {
		id := fmt.Sprintf("root-%02d", i)
		roots[i] = TableLineageRoot{OutputName: id, NodeID: id}
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Project", Column: id}
		edges := make([]ColumnLineageGraphEdge, 0, branchCount)
		for branch := 0; branch < branchCount; branch++ {
			target := fmt.Sprintf("branch-%02d", branch)
			edges = append(edges, ColumnLineageGraphEdge{
				From: id, To: target, SourcePath: []string{fmt.Sprintf("root-field-%d", i), fmt.Sprintf("branch-field-%d", branch)},
			})
		}
		adj[id] = edges
	}
	for branch := 0; branch < branchCount; branch++ {
		id := fmt.Sprintf("branch-%02d", branch)
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Transform", Column: id}
		adj[id] = []ColumnLineageGraphEdge{
			{From: id, To: "shared-a", SourcePath: []string{"shared", "a"}},
			{From: id, To: "shared-b", SourcePath: []string{"shared", "b"}},
		}
	}
	byID["shared-a"] = ColumnLineageGraphNode{ID: "shared-a", PlanNodeID: "source-a", Operation: "Source", Column: "a", Terminal: true}
	byID["shared-b"] = ColumnLineageGraphNode{ID: "shared-b", PlanNodeID: "source-b", Operation: "Source", Column: "b", Terminal: true}

	want := referenceTableColumnDependencyRows(roots, byID, adj)
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("high-fanout shared-DAG traversal differs from reference: got %d rows, want %d", len(got), len(want))
	}
	for i, row := range got {
		if len(row.SourceReferences) != branchCount*2 {
			t.Fatalf("root %d emitted %d references, want %d", i, len(row.SourceReferences), branchCount*2)
		}
	}
}

func TestTableColumnDependencyDenseIndexDeepChainParity(t *testing.T) {
	const depth = 512
	byID := make(map[string]ColumnLineageGraphNode, depth+1)
	adj := make(map[string][]ColumnLineageGraphEdge, depth)
	for i := 0; i < depth; i++ {
		id := fmt.Sprintf("node-%03d", i)
		next := fmt.Sprintf("node-%03d", i+1)
		byID[id] = ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Transform", Column: id}
		adj[id] = []ColumnLineageGraphEdge{{From: id, To: next, SourcePath: []string{fmt.Sprintf("segment-%d", i%11)}}}
	}
	byID["node-512"] = ColumnLineageGraphNode{ID: "node-512", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true}
	roots := []TableLineageRoot{{OutputName: "deep-output", NodeID: "node-000"}}
	want := referenceTableColumnDependencyRows(roots, byID, adj)
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("deep-chain traversal differs from reference")
	}
	if len(got) != 1 || len(got[0].SourceReferences) != 1 || len(got[0].SourceReferences[0].Path) != depth {
		t.Fatalf("deep path length mismatch: %#v", got)
	}
}


func TestTableColumnDependencyGraphIndexReuseAcrossRootBatches(t *testing.T) {
	byID := map[string]ColumnLineageGraphNode{
		"root-a": {ID: "root-a", PlanNodeID: "pa", Operation: "Project", Column: "out-a"},
		"root-b": {ID: "root-b", PlanNodeID: "pb", Operation: "Project", Column: "out-b"},
		"source": {ID: "source", PlanNodeID: "ps", Operation: "Source", Column: "value", Terminal: true},
	}
	adj := map[string][]ColumnLineageGraphEdge{
		"root-a": {{From: "root-a", To: "source", SourcePath: []string{"a", "value"}}},
		"root-b": {{From: "root-b", To: "source", SourcePath: []string{"b", "value"}}},
	}
	graph := indexTableColumnDependencies(byID, adj)
	workspace := &tableColumnDependencyWorkspace{}
	firstRoots := []TableLineageRoot{{OutputName: "A", NodeID: "root-a"}}
	secondRoots := []TableLineageRoot{{OutputName: "B", NodeID: "root-b"}}

	first := buildTableColumnDependencyRowsWithGraphIndex(firstRoots, graph, workspace)
	second := buildTableColumnDependencyRowsWithGraphIndex(secondRoots, graph, workspace)
	wantFirst := referenceTableColumnDependencyRows(firstRoots, byID, adj)
	wantSecond := referenceTableColumnDependencyRows(secondRoots, byID, adj)
	if !reflect.DeepEqual(first, wantFirst) {
		t.Fatalf("first indexed batch mismatch: got %#v want %#v", first, wantFirst)
	}
	if !reflect.DeepEqual(second, wantSecond) {
		t.Fatalf("second indexed batch mismatch: got %#v want %#v", second, wantSecond)
	}
	if !reflect.DeepEqual(second[0].SourceReferences[0].Path, []string{"b", "value"}) {
		t.Fatalf("path interning leaked state across batches: %#v", second[0].SourceReferences[0].Path)
	}
}


func TestTableColumnDependencyStructuredIdentityMatchesLegacyIdentity(t *testing.T) {
	byID := map[string]ColumnLineageGraphNode{
		"root": {ID: "root", PlanNodeID: "root-plan", Operation: "Project", Column: "out"},
		"source-a": {ID: "source-a", PlanNodeID: "same-plan", Operation: "Source", Column: "value", Terminal: true},
		"source-b": {ID: "source-b", PlanNodeID: "same-plan", Operation: "DifferentOperation", Column: "value", Terminal: true},
		"source-c": {ID: "source-c", PlanNodeID: "other-plan", Operation: "Source", Column: "value", Terminal: true},
	}
	adj := map[string][]ColumnLineageGraphEdge{
		"root": {
			{From: "root", To: "source-a", SourcePath: []string{"shared", "field"}},
			{From: "root", To: "source-b", SourcePath: []string{"shared", "field"}},
			{From: "root", To: "source-c", SourcePath: []string{"shared", "field"}},
		},
	}
	roots := []TableLineageRoot{{OutputName: "output", NodeID: "root"}}
	want := referenceTableColumnDependencyRows(roots, byID, adj)
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, adj, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("structured identity changed legacy deduplication: got %#v want %#v", got, want)
	}
	if len(got) != 1 || len(got[0].SourceReferences) != 2 {
		t.Fatalf("want two identities (same plan/path deduplicated, other plan retained), got %#v", got)
	}
}

func TestTableColumnDependencyStructuredIdentityIncludesTerminalFallbackPath(t *testing.T) {
	byID := map[string]ColumnLineageGraphNode{
		"root": {ID: "root", PlanNodeID: "root-plan", Operation: "Project", Column: "out"},
		"source": {ID: "source", PlanNodeID: "source-plan", Operation: "Source", Column: "value", Terminal: true, SourcePath: []string{"terminal", "fallback"}},
	}
	roots := []TableLineageRoot{{OutputName: "output", NodeID: "root"}}
	want := referenceTableColumnDependencyRows(roots, byID, map[string][]ColumnLineageGraphEdge{})
	got := buildTableColumnDependencyRowsWithWorkspace(roots, byID, map[string][]ColumnLineageGraphEdge{}, &tableColumnDependencyWorkspace{})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("terminal fallback path identity mismatch: got %#v want %#v", got, want)
	}
}


func TestTableColumnDependencyAppendIntoReusableResultBuffer(t *testing.T) {
	byID := map[string]ColumnLineageGraphNode{
		"root-a": {ID: "root-a", PlanNodeID: "pa", Operation: "Project", Column: "out-a"},
		"root-b": {ID: "root-b", PlanNodeID: "pb", Operation: "Project", Column: "out-b"},
		"source": {ID: "source", PlanNodeID: "ps", Operation: "Source", Column: "value", Terminal: true},
	}
	adj := map[string][]ColumnLineageGraphEdge{
		"root-a": {{From: "root-a", To: "source", SourcePath: []string{"a", "value"}}},
		"root-b": {{From: "root-b", To: "source", SourcePath: []string{"b", "value"}}},
	}
	graph := indexTableColumnDependencies(byID, adj)
	workspace := &tableColumnDependencyWorkspace{}
	prefix := TableColumnDependency{OutputName: "existing"}
	dst := make([]TableColumnDependency, 1, 4)
	dst[0] = prefix
	backing := &dst[0]
	first := []TableLineageRoot{{OutputName: "A", NodeID: "root-a"}}
	second := []TableLineageRoot{{OutputName: "B", NodeID: "root-b"}}

	dst = appendTableColumnDependencyRowsWithGraphIndex(dst, first, graph, workspace)
	dst = appendTableColumnDependencyRowsWithGraphIndex(dst, second, graph, workspace)
	want := []TableColumnDependency{prefix}
	want = append(want, referenceTableColumnDependencyRows(first, byID, adj)...)
	want = append(want, referenceTableColumnDependencyRows(second, byID, adj)...)
	if !reflect.DeepEqual(dst, want) {
		t.Fatalf("appended rows mismatch: got %#v want %#v", dst, want)
	}
	if backing != &dst[0] {
		t.Fatal("append helper unexpectedly replaced caller's backing array")
	}
	if !reflect.DeepEqual(dst[2].SourceReferences[0].Path, []string{"b", "value"}) {
		t.Fatalf("workspace state leaked between append batches: %#v", dst[2].SourceReferences[0].Path)
	}
}

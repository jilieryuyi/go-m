package runtime

import (
	"fmt"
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
		queue: []tableColumnDependencyState{{nodeID: "stale"}},
		visited: map[tableColumnDependencyVisitKey]uint64{
			{nodeID: "stale", path: "[]"}: 7,
		},
		seenSources: map[string]uint64{"stale": 7},
		seenReferences: map[string]uint64{"stale": 7},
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

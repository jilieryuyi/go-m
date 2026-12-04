package runtime

import (
	"math/rand"
	"reflect"
	"strconv"
	"testing"
)

func TestTableLineageGraphIndexApplyGraphSnapshotMatchesTarget(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}, {OutputName: "keep", NodeID: "keep"}, {OutputName: "orphan", NodeID: "orphan"}, {OutputName: "orphan", NodeID: "orphan"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "old", PlanNodeID: "p1", Operation: "Source", Column: "old", Terminal: true},
			{ID: "keep", PlanNodeID: "p2", Operation: "Source", Column: "keep", Terminal: true},
			{ID: "orphan", PlanNodeID: "p3", Operation: "Source", Column: "orphan", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "old"}},
	}
	index, err := NewTableLineageGraphIndex(before)
	if err != nil { t.Fatal(err) }
	target := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}, {OutputName: "keep", NodeID: "keep"}, {OutputName: "new", NodeID: "new"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out", SourcePath: []string{"updated"}},
			{ID: "keep", PlanNodeID: "p2", Operation: "Source", Column: "keep", Terminal: true},
			{ID: "new", PlanNodeID: "p4", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "new", SourceInputIndex: 1}},
	}
	next, diff, err := index.ApplyGraphSnapshot(target)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), target) { t.Fatalf("applied graph differs from target: %#v", next.Graph()) }
	if len(diff.AddedNodes) != 1 || len(diff.RemovedNodes) != 1 || len(diff.ChangedNodes) != 1 ||
		len(diff.AddedEdges) != 1 || len(diff.RemovedEdges) != 1 {
		t.Fatalf("unexpected derived diff: %#v", diff)
	}
	if !reflect.DeepEqual(index.Graph(), before) { t.Fatal("applying target mutated the original index") }
	if err := next.ValidateStableSlotMappings(); err != nil { t.Fatalf("stable slot mapping invalid: %v", err) }
}

func TestTableLineageGraphIndexApplyGraphSnapshotHandlesChangedEdgeMetadata(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source", SourceInputIndex: 0, References: []ColumnDependencyReference{{Column: "old"}}}},
	}
	index, err := NewTableLineageGraphIndex(before)
	if err != nil { t.Fatal(err) }
	target := cloneTableLineageGraph(before)
	target.Edges[0].References[0].Column = "new"
	next, diff, err := index.ApplyGraphSnapshot(target)
	if err != nil { t.Fatal(err) }
	if len(diff.ChangedEdges) != 1 { t.Fatalf("changed edges = %#v", diff.ChangedEdges) }
	if !reflect.DeepEqual(next.Graph(), target) { t.Fatal("changed edge metadata not applied") }
	if got := index.Graph().Edges[0].References[0].Column; got != "old" { t.Fatalf("base snapshot mutated: %q", got) }
}

func TestTableLineageGraphIndexApplyGraphSnapshotRandomizedMatchesFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(643))
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0"}},
		Nodes: make([]ColumnLineageGraphNode, 24),
	}
	for n := range graph.Nodes {
		graph.Nodes[n] = ColumnLineageGraphNode{
			ID: fmtLineageTestID(n), PlanNodeID: fmtLineageTestID(n), Operation: "Project",
			Column: fmtLineageTestID(n), Terminal: n == 23,
		}
	}
	for n := 0; n < 23; n++ {
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: fmtLineageTestID(n), To: fmtLineageTestID(n+1), SourceInputIndex: n})
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	for revision := 0; revision < 40; revision++ {
		target := cloneTableLineageGraph(graph)
		// Change metadata on an existing internal node; this also exercises the
		// conservative fallback while preserving all graph identities.
		position := 1 + rng.Intn(22)
		target.Nodes[position].SourcePath = []string{fmtLineageTestID(revision)}
		next, _, err := index.ApplyGraphSnapshot(target)
		if err != nil { t.Fatalf("revision %d: %v", revision, err) }
		full, err := NewTableLineageGraphIndex(target)
		if err != nil { t.Fatalf("revision %d full rebuild: %v", revision, err) }
		if !reflect.DeepEqual(next.Graph(), full.Graph()) ||
			!reflect.DeepEqual(next.forward, full.forward) ||
			!reflect.DeepEqual(next.reverse, full.reverse) ||
			!reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("revision %d incremental snapshot differs from full rebuild", revision)
		}
		graph, index = target, next
	}
}

func fmtLineageTestID(n int) string {
	return "node_" + strconv.Itoa(n)
}

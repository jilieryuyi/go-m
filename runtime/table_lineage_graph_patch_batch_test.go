package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func TestTableLineageGraphIndexBatchedEdgePatchMatchesFullRebuild(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
			{OutputName: "out_c", NodeID: "root_c"},
			{OutputName: "out_d", NodeID: "root_d"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "root_b", PlanNodeID: "p1", Operation: "Project", Column: "out_b"},
			{ID: "root_c", PlanNodeID: "p2", Operation: "Project", Column: "out_c"},
			{ID: "root_d", PlanNodeID: "p3", Operation: "Project", Column: "out_d"},
			{ID: "branch", PlanNodeID: "p4", Operation: "Join", Column: "branch"},
			{ID: "source_a", PlanNodeID: "p5", Operation: "Source", Column: "a", Terminal: true},
			{ID: "source_b", PlanNodeID: "p6", Operation: "Source", Column: "b", Terminal: true},
			{ID: "source_c", PlanNodeID: "p7", Operation: "Source", Column: "c", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "branch"},
			{From: "root_b", To: "branch"},
			{From: "root_c", To: "source_a"},
			{From: "root_d", To: "source_b"},
			{From: "branch", To: "source_a", SourceInputIndex: 0, SourcePath: []string{"old_a"}},
			{From: "branch", To: "source_b", SourceInputIndex: 1, SourcePath: []string{"old_b"}},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create base index: %v", err)
	}
	removed := []ColumnLineageGraphEdge{graph.Edges[4], graph.Edges[5]}
	added := []ColumnLineageGraphEdge{
		{From: "branch", To: "source_c", SourceInputIndex: 0, SourcePath: []string{"new_c"}},
		{From: "branch", To: "source_c", SourceInputIndex: 1, SourcePath: []string{"alternate_c"}},
	}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedEdges: removed, AddedEdges: added})
	if err != nil {
		t.Fatalf("apply batched patch: %v", err)
	}
	expected := cloneTableLineageGraph(graph)
	expected.Edges = append(expected.Edges[:4], added...)
	full, err := NewTableLineageGraphIndex(expected)
	if err != nil {
		t.Fatalf("build full index: %v", err)
	}
	if !reflect.DeepEqual(next.Graph(), full.Graph()) {
		t.Fatalf("graph differs from full rebuild")
	}
	if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
		t.Fatalf("adjacency differs from full rebuild")
	}
	if !reflect.DeepEqual(next.topological, full.topological) {
		t.Fatalf("topological order differs: got %v want %v", next.topological, full.topological)
	}
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("dependency matrix differs:\n got %#v\nwant %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if len(base.forward["branch"]) != 2 || base.forward["branch"][0].To != "source_a" || base.forward["branch"][1].To != "source_b" {
		t.Fatalf("base forward bucket mutated: %#v", base.forward["branch"])
	}
	if len(next.forward["branch"]) != 2 || next.forward["branch"][0].To != "source_c" || next.forward["branch"][1].To != "source_c" {
		t.Fatalf("updated bucket lost or reordered additions: %#v", next.forward["branch"])
	}
	if _, exists := next.reverse["source_b"]; !exists || len(next.reverse["source_b"]) != 1 {
		t.Fatalf("unrelated reverse edge should remain: %#v", next.reverse["source_b"])
	}
	added[0].SourcePath[0] = "caller_mutation"
	if next.forward["branch"][0].SourcePath[0] != "new_c" {
		t.Fatalf("added edge aliases caller data: %#v", next.forward["branch"][0])
	}
}

func BenchmarkTableLineageGraphBatchedHighFanOutPatch(b *testing.B) {
	const fanOut = 2048
	graph := TableLineageGraph{
		Roots: make([]TableLineageRoot, 0, fanOut+1),
		Nodes: make([]ColumnLineageGraphNode, 0, fanOut+1),
		Edges: make([]ColumnLineageGraphEdge, 0, fanOut),
	}
	graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: "out", NodeID: "root"})
	graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: "root", PlanNodeID: "root", Operation: "Project", Column: "out"})
	for n := 0; n < fanOut; n++ {
		id := fmt.Sprintf("source_%d", n)
		graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{ID: id, PlanNodeID: id, Operation: "Source", Column: id, Terminal: true})
		graph.Roots = append(graph.Roots, TableLineageRoot{OutputName: id, NodeID: id})
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{From: "root", To: id, SourceInputIndex: n})
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		b.Fatal(err)
	}
	removed := make([]ColumnLineageGraphEdge, 0, fanOut/2)
	added := make([]ColumnLineageGraphEdge, 0, fanOut/2)
	for n := 0; n < fanOut/2; n++ {
		edge := graph.Edges[n]
		removed = append(removed, edge)
		edge.SourceInputIndex += fanOut
		edge.SourcePath = []string{"replacement"}
		added = append(added, edge)
	}
	patch := TableLineageGraphChangeSet{RemovedEdges: removed, AddedEdges: added}
	b.ReportAllocs()
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := index.ApplyChanges(patch); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTableLineageGraphIndexRandomizedEdgePatchesMatchFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(615))
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_0", NodeID: "node_0"},
			{OutputName: "out_1", NodeID: "node_1"},
			{OutputName: "out_2", NodeID: "node_2"},
		},
		Nodes: make([]ColumnLineageGraphNode, 20),
	}
	for n := range graph.Nodes {
		graph.Nodes[n] = ColumnLineageGraphNode{
			ID: fmt.Sprintf("node_%d", n), PlanNodeID: fmt.Sprintf("plan_%d", n),
			Operation: "Project", Column: fmt.Sprintf("column_%d", n),
			Terminal: n >= 18,
		}
	}
	for from := 0; from < 19; from++ {
		to := from + 1
		graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
			From: fmt.Sprintf("node_%d", from), To: fmt.Sprintf("node_%d", to),
			SourceInputIndex: to, SourcePath: []string{fmt.Sprintf("initial_%d", from)},
		})
	}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create initial index: %v", err)
	}

	for revision := 0; revision < 80; revision++ {
		removed := make([]ColumnLineageGraphEdge, 0, 3)
		added := make([]ColumnLineageGraphEdge, 0, 3)
		working := append([]ColumnLineageGraphEdge(nil), graph.Edges...)
		removeCount := 1 + rng.Intn(3)
		for n := 0; n < removeCount && len(working) > 1; n++ {
			position := rng.Intn(len(working))
			removed = append(removed, working[position])
			working = append(working[:position], working[position+1:]...)
		}
		addCount := 1 + rng.Intn(3)
		for n := 0; n < addCount; n++ {
			for attempt := 0; attempt < 200; attempt++ {
				from := rng.Intn(18)
				to := from + 1 + rng.Intn(19-from)
				edge := ColumnLineageGraphEdge{
					From: fmt.Sprintf("node_%d", from), To: fmt.Sprintf("node_%d", to),
					SourceInputIndex: to,
					SourcePath: []string{fmt.Sprintf("revision_%d_edge_%d", revision, n)},
				}
				duplicate := false
				for _, existing := range working {
					if tableLineageEdgeKey(existing) == tableLineageEdgeKey(edge) {
						duplicate = true
						break
					}
				}
				for _, existing := range added {
					if tableLineageEdgeKey(existing) == tableLineageEdgeKey(edge) {
						duplicate = true
						break
					}
				}
				if duplicate {
					continue
				}
				added = append(added, edge)
				break
			}
		}

		next, err := index.ApplyChanges(TableLineageGraphChangeSet{
			RemovedEdges: removed, AddedEdges: added,
		})
		if err != nil {
			t.Fatalf("revision %d apply patch: %v", revision, err)
		}
		candidate := cloneTableLineageGraph(graph)
		removedKeys := make(map[string]struct{}, len(removed))
		for _, edge := range removed {
			removedKeys[tableLineageEdgeKey(edge)] = struct{}{}
		}
		candidate.Edges = candidate.Edges[:0]
		for _, edge := range graph.Edges {
			if _, drop := removedKeys[tableLineageEdgeKey(edge)]; !drop {
				candidate.Edges = append(candidate.Edges, edge)
			}
		}
		candidate.Edges = append(candidate.Edges, added...)
		full, err := NewTableLineageGraphIndex(candidate)
		if err != nil {
			t.Fatalf("revision %d full rebuild: %v", revision, err)
		}
		if !reflect.DeepEqual(next.Graph(), full.Graph()) {
			t.Fatalf("revision %d graph differs from full rebuild", revision)
		}
		if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
			t.Fatalf("revision %d adjacency differs from full rebuild", revision)
		}
		if !reflect.DeepEqual(next.topological, full.topological) {
			t.Fatalf("revision %d topological order differs", revision)
		}
		if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("revision %d dependency matrix differs from full rebuild", revision)
		}
		graph = candidate
		index = next
	}
}

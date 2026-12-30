package runtime

import (
	"context"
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
	if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
		t.Fatalf("incremental topological order is invalid: %v", next.topological)
	}
	if !isValidTableLineageTopologicalOrder(full.topological, full.graph.Nodes, full.forward, full.positions) {
		t.Fatalf("full rebuild topological order is invalid: %v", full.topological)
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
		if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
			t.Fatalf("revision %d incremental topological order is invalid", revision)
		}
		if !isValidTableLineageTopologicalOrder(full.topological, full.graph.Nodes, full.forward, full.positions) {
			t.Fatalf("revision %d full rebuild topological order is invalid", revision)
		}
		if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("revision %d dependency matrix differs from full rebuild", revision)
		}
		graph = candidate
		index = next
	}
}

func isValidTableLineageTopologicalOrder(order []int, nodes []ColumnLineageGraphNode, forward map[string][]ColumnLineageGraphEdge, positions map[string]int) bool {
	if len(order) != len(nodes) {
		return false
	}
	rank := make([]int, len(nodes))
	seen := make([]bool, len(nodes))
	for position, nodeIndex := range order {
		if nodeIndex < 0 || nodeIndex >= len(nodes) || seen[nodeIndex] {
			return false
		}
		seen[nodeIndex] = true
		rank[nodeIndex] = position
	}
	for from, edges := range forward {
		fromPosition, ok := positions[from]
		if !ok {
			return false
		}
		for _, edge := range edges {
			toPosition, ok := positions[edge.To]
			if !ok || rank[fromPosition] >= rank[toPosition] {
				return false
			}
		}
	}
	return true
}

func TestTableLineageGraphIndexReusesTopologicalOrderForForwardPatches(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "n0", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "n1", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "n2", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
			{ID: "n3", PlanNodeID: "p3", Operation: "Source", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "n0", To: "n1"},
			{From: "n1", To: "n2"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatal(err)
	}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "n0", To: "n3", SourceInputIndex: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(base.topological) == 0 || &next.topological[0] != &base.topological[0] {
		t.Fatal("order-preserving edge patch should share the immutable topological order")
	}
	if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
		t.Fatal("reused topological order does not satisfy the updated graph")
	}
	if len(base.topologicalRanks) == 0 || &next.topologicalRanks[0] != &base.topologicalRanks[0] {
		t.Fatal("order-preserving patch should share the cached rank index")
	}

	reordered, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "n3", To: "n0", SourceInputIndex: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if &reordered.topological[0] == &base.topological[0] {
		t.Fatal("backward edge insertion must not reuse the old topological order")
	}
	if !reflect.DeepEqual(reordered.topological, []int{3, 0, 1, 2}) {
		t.Fatalf("expected bounded interval reorder [3 0 1 2], got %v", reordered.topological)
	}
	if len(reordered.topologicalRanks) == 0 || &reordered.topologicalRanks[0] == &base.topologicalRanks[0] {
		t.Fatal("backward edge insertion must rebuild the cached rank index")
	}
	if !isValidTableLineageTopologicalOrder(reordered.topological, reordered.graph.Nodes, reordered.forward, reordered.positions) {
		t.Fatal("rebuilt topological order is invalid")
	}
}

func TestTableLineageGraphIndexRepairsBackwardEdgeWithinAffectedInterval(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "n0", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "n1", PlanNodeID: "p1", Operation: "Transform", Column: "a"},
			{ID: "n2", PlanNodeID: "p2", Operation: "Transform", Column: "b"},
			{ID: "n3", PlanNodeID: "p3", Operation: "Source", Column: "src", Terminal: true},
			{ID: "n4", PlanNodeID: "p4", Operation: "Source", Column: "untouched", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "n0", To: "n1"},
			{From: "n2", To: "n3"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(base.topological, []int{0, 2, 4, 1, 3}) {
		t.Fatalf("unexpected base topological order: %v", base.topological)
	}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "n3", To: "n1", SourceInputIndex: 1}},
	})
	if err != nil { t.Fatal(err) }
	if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
		t.Fatalf("repaired order is invalid: %v", next.topological)
	}
	if !reflect.DeepEqual(next.topological, []int{0, 2, 4, 3, 1}) {
		t.Fatalf("unexpected stable interval repair: %v", next.topological)
	}
	if !reflect.DeepEqual(base.topological, []int{0, 2, 4, 1, 3}) {
		t.Fatalf("base immutable topological order changed: %v", base.topological)
	}
	if len(next.topologicalRanks) != len(next.graph.Nodes) {
		t.Fatalf("rank cache length mismatch: %d", len(next.topologicalRanks))
	}
}

func TestTableLineageGraphIndexRejectsCycleWithoutMutatingSnapshot(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "a"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "a", PlanNodeID: "a", Operation: "Project", Column: "a"},
			{ID: "b", PlanNodeID: "b", Operation: "Source", Column: "b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "a", To: "b"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	_, err = base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "b", To: "a", SourceInputIndex: 1}},
	})
	if err == nil { t.Fatal("expected cycle-producing patch to be rejected") }
	if len(base.graph.Edges) != 1 || base.graph.Edges[0].From != "a" || base.graph.Edges[0].To != "b" {
		t.Fatalf("rejected patch mutated base snapshot: %#v", base.graph.Edges)
	}
}

func TestTableLineageGraphIndexAppendsDisconnectedNodesIncrementally(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedNodes: []ColumnLineageGraphNode{
			{ID: "orphan", PlanNodeID: "p2", Operation: "Source", Column: "orphan", Terminal: true},
			{ID: "orphan2", PlanNodeID: "p3", Operation: "Transform", Column: "orphan2"},
		},
	})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) { t.Fatal("appended graph differs from full rebuild") }
	if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
		t.Fatal("appended adjacency differs from full rebuild")
	}
	if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
		t.Fatalf("appended topological order is invalid: %v", next.topological)
	}
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("dependency matrix differs: got %#v want %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if next.positions["root"] != base.positions["root"] || next.positions["source"] != base.positions["source"] {
		t.Fatal("append changed an existing stable node position")
	}
	if next.positions["orphan"] != 2 || next.positions["orphan2"] != 3 {
		t.Fatalf("unexpected appended positions: %#v", next.positions)
	}
	if len(next.terminalPositions) != len(base.terminalPositions)+1 {
		t.Fatalf("terminal position index not extended: %v", next.terminalPositions)
	}
	if len(base.graph.Nodes) != 2 || len(base.topological) != 2 {
		t.Fatal("append mutated base snapshot")
	}
}

func TestTableLineageGraphIndexAppendedNodeWithNewRootUpdatesRootIndex(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	roots := []TableLineageRoot{
		{OutputName: "out", NodeID: "root"},
		{OutputName: "new_out", NodeID: "new_root"},
	}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedNodes: []ColumnLineageGraphNode{{ID: "new_root", PlanNodeID: "p1", Operation: "Source", Column: "new_out", Terminal: true}},
		Roots: &roots,
	})
	if err != nil { t.Fatal(err) }
	if next.roots["new_out"] != "new_root" {
		t.Fatalf("new root lookup missing: %#v", next.roots)
	}
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("root dependency matrix differs: got %#v want %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
}

func TestTableLineageGraphIndexAppendsNodesAndEdgesIncrementally(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "existing", PlanNodeID: "p1", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "existing"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedNodes: []ColumnLineageGraphNode{
			{ID: "new_mid", PlanNodeID: "p2", Operation: "Transform", Column: "mid"},
			{ID: "new_source", PlanNodeID: "p3", Operation: "Source", Column: "new_src", Terminal: true},
		},
		AddedEdges: []ColumnLineageGraphEdge{
			{From: "root", To: "new_mid", SourceInputIndex: 1},
			{From: "new_mid", To: "new_source", SourceInputIndex: 0},
		},
	})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) { t.Fatal("composed append graph differs from full rebuild") }
	if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
		t.Fatal("composed append adjacency differs from full rebuild")
	}
	if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
		t.Fatalf("composed append topological order is invalid: %v", next.topological)
	}
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("composed append dependency matrix differs: got %#v want %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if next.positions["root"] != base.positions["root"] || next.positions["existing"] != base.positions["existing"] {
		t.Fatal("composed append changed existing node positions")
	}
	if !reflect.DeepEqual(base.Graph(), graph) { t.Fatal("composed append mutated base graph") }
}

func TestTableLineageGraphIndexRemovesIsolatedTailNodesWithoutRenumbering(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}, {OutputName: "tail_out", NodeID: "tail_root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "src", Terminal: true},
			{ID: "tail_root", PlanNodeID: "p2", Operation: "Project", Column: "tail_out"},
			{ID: "tail_leaf", PlanNodeID: "p3", Operation: "Source", Column: "tail_leaf", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	withTail, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedNodes: []ColumnLineageGraphNode{
			{ID: "orphan_a", PlanNodeID: "p4", Operation: "Source", Column: "orphan_a", Terminal: true},
			{ID: "orphan_b", PlanNodeID: "p5", Operation: "Source", Column: "orphan_b", Terminal: true},
		},
	})
	if err != nil { t.Fatal(err) }
	before := withTail.Graph()
	next, err := withTail.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"orphan_a", "orphan_b"}})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) { t.Fatal("tail deletion graph differs from full rebuild") }
	if !reflect.DeepEqual(next.topological, full.topological) { t.Fatalf("topological order differs: %v vs %v", next.topological, full.topological) }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) { t.Fatal("dependency matrix differs from full rebuild") }
	if _, exists := next.positions["root"]; !exists || next.positions["root"] != withTail.positions["root"] {
		t.Fatal("surviving node position changed after tail deletion")
	}
	if _, exists := next.positions["orphan_a"]; exists { t.Fatal("deleted node remains indexed") }
	if _, exists := next.roots["tail_out"]; !exists { t.Fatal("unrelated root was lost") }
	if len(withTail.Graph().Nodes) != len(before.Nodes) || len(base.Graph().Nodes) != len(graph.Nodes) {
		t.Fatal("tail deletion mutated a prior snapshot")
	}
	if len(next.terminalPositions) != len(full.terminalPositions) {
		t.Fatalf("terminal positions differ: %v vs %v", next.terminalPositions, full.terminalPositions)
	}
}

func TestTableLineageGraphIndexDeletionWithIncidentEdgesUsesIncrementalPath(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "source", PlanNodeID: "p1", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"source"}})
	if err != nil { t.Fatal(err) }
	if len(next.Graph().Edges) != 0 || len(next.Graph().Nodes) != 1 {
		t.Fatalf("incident edges were not removed with node: %#v", next.Graph())
	}
	if len(next.Graph().Roots) != 1 || next.Graph().Roots[0].NodeID != "root" {
		t.Fatalf("unrelated root was not preserved: %#v", next.Graph().Roots)
	}
	if len(base.Graph().Edges) != 1 || len(base.Graph().Nodes) != 2 {
		t.Fatal("node deletion mutated base snapshot")
	}
}

func TestTableLineageGraphIndexStableSlotsSurviveInteriorDeletionAndNeverReuse(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "middle"}, {From: "middle", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	rootSlot, _ := base.StableSlot("root")
	middleSlot, _ := base.StableSlot("middle")
	sourceSlot, _ := base.StableSlot("source")
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	if _, ok := next.StableSlot("middle"); ok { t.Fatal("deleted node still has a live slot mapping") }
	if got, ok := next.StableSlot("root"); !ok || got != rootSlot { t.Fatalf("root slot changed: %d, %v", got, ok) }
	if got, ok := next.StableSlot("source"); !ok || got != sourceSlot { t.Fatalf("source slot changed: %d, %v", got, ok) }
	if next.StableSlotCount() != base.StableSlotCount() { t.Fatal("deletion unexpectedly compacted the slot table") }
	slots := next.StableSlotIDs()
	if slots[middleSlot] != "" { t.Fatalf("deleted slot is not a tombstone: %#v", slots) }
	if slots[rootSlot] != "root" || slots[sourceSlot] != "source" { t.Fatalf("surviving slots changed: %#v", slots) }
	added, err := next.ApplyChanges(TableLineageGraphChangeSet{AddedNodes: []ColumnLineageGraphNode{
		{ID: "replacement", PlanNodeID: "p3", Operation: "Source", Column: "replacement", Terminal: true},
	}})
	if err != nil { t.Fatal(err) }
	replacementSlot, ok := added.StableSlot("replacement")
	if !ok || replacementSlot != base.StableSlotCount() { t.Fatalf("new node reused a tombstone or got wrong slot: %d, %v", replacementSlot, ok) }
	if _, ok := added.StableSlot("middle"); ok { t.Fatal("deleted identity was resurrected") }
	if len(base.Graph().Nodes) != 3 || base.StableSlotIDs()[middleSlot] != "middle" { t.Fatal("old snapshot's slot table was mutated") }
}

func TestTableLineageGraphIndexStableSlotMetadataIsDetached(t *testing.T) {
	graph := TableLineageGraph{Nodes: []ColumnLineageGraphNode{
		{ID: "a", PlanNodeID: "p0", Operation: "Source", Column: "a", Terminal: true},
	}}
	index, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	slots := index.StableSlotIDs()
	slots[0] = "caller"
	if got := index.StableSlotIDs()[0]; got != "a" { t.Fatalf("slot table aliases caller: %q", got) }
}

func TestTableLineageGraphIndexStableSlotDenseMappingsAcrossInteriorDeletion(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "middle"}, {From: "middle", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	if err := base.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	middleSlot, _ := base.StableSlot("middle")
	sourceSlot, _ := base.StableSlot("source")
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	if err := next.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	if err := next.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	if _, ok := next.DensePositionForSlot(middleSlot); ok { t.Fatal("deleted slot resolved to a dense position") }
	if got, ok := next.DensePositionForSlot(sourceSlot); !ok || got != 1 { t.Fatalf("source slot mapping = %d, %v; want dense position 1", got, ok) }
	if got, ok := next.StableSlotForDensePosition(1); !ok || got != sourceSlot { t.Fatalf("dense position 1 maps to slot %d, %v; want %d", got, ok, sourceSlot) }
	if got := next.SlotToDense(); got[middleSlot] != -1 { t.Fatalf("deleted slot mapping is not -1: %v", got) }
	added, err := next.ApplyChanges(TableLineageGraphChangeSet{AddedNodes: []ColumnLineageGraphNode{
		{ID: "new", PlanNodeID: "p3", Operation: "Source", Column: "new", Terminal: true},
	}})
	if err != nil { t.Fatal(err) }
	if err := added.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	if err := added.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	newSlot, ok := added.StableSlot("new")
	if !ok { t.Fatal("new slot missing") }
	if dense, ok := added.DensePositionForSlot(newSlot); !ok || dense != 2 { t.Fatalf("new slot maps to dense %d, %v; want 2", dense, ok) }
	if slot, ok := added.StableSlotForDensePosition(2); !ok || slot != newSlot { t.Fatalf("dense position 2 maps to %d, %v; want %d", slot, ok, newSlot) }
	if err := base.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
}
func TestTableLineageGraphIndexStableSlotDenseMappingsAreDetached(t *testing.T) {
	index, err := NewTableLineageGraphIndex(TableLineageGraph{Nodes: []ColumnLineageGraphNode{
		{ID: "a", PlanNodeID: "p0", Operation: "Source", Column: "a", Terminal: true},
	}})
	if err != nil { t.Fatal(err) }
	slotToDense := index.SlotToDense()
	denseToSlot := index.DenseToSlot()
	slotToDense[0] = 999
	denseToSlot[0] = 999
	if got := index.SlotToDense()[0]; got != 0 { t.Fatalf("slotToDense aliases caller: %d", got) }
	if got := index.DenseToSlot()[0]; got != 0 { t.Fatalf("denseToSlot aliases caller: %d", got) }
}

func TestTableLineageGraphIndexStableSlotDenseMappingsSurviveEdgeAndMetadataPatches(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "branch", PlanNodeID: "p1", Operation: "Transform", Column: "branch"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	rootSlot, _ := base.StableSlot("root")
	branchSlot, _ := base.StableSlot("branch")
	sourceSlot, _ := base.StableSlot("source")
	edgePatched, err := base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{{From: "root", To: "branch"}},
	})
	if err != nil { t.Fatal(err) }
	if err := edgePatched.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	metadataPatched, err := edgePatched.ApplyChanges(TableLineageGraphChangeSet{
		UpdatedNodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "renamed"},
		},
	})
	if err != nil { t.Fatal(err) }
	if err := metadataPatched.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	if err := metadataPatched.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	for id, want := range map[string]int{"root": rootSlot, "branch": branchSlot, "source": sourceSlot} {
		if got, ok := metadataPatched.StableSlot(id); !ok || got != want { t.Fatalf("%s stable slot = %d, %v; want %d", id, got, ok, want) }
		dense, ok := metadataPatched.DensePositionForSlot(want)
		if !ok { t.Fatalf("%s stable slot did not resolve", id) }
		if got, ok := metadataPatched.StableSlotForDensePosition(dense); !ok || got != want {
			t.Fatalf("%s mapping round trip = %d, %v; want %d", id, got, ok, want)
		}
	}
}

func TestTableLineageGraphIndexStableSlotAdjacencyTracksEdgePatches(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "root"},
			{ID: "branch", PlanNodeID: "p1", Operation: "Transform", Column: "branch"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "branch", SourcePath: []string{"old"}}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	if err := base.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	rootSlot, _ := base.StableSlot("root")
	branchSlot, _ := base.StableSlot("branch")
	sourceSlot, _ := base.StableSlot("source")
	oldEdge := graph.Edges[0]
	newEdge := ColumnLineageGraphEdge{From: "branch", To: "source", SourcePath: []string{"new"}}
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		RemovedEdges: []ColumnLineageGraphEdge{oldEdge},
		AddedEdges: []ColumnLineageGraphEdge{newEdge},
	})
	if err != nil { t.Fatal(err) }
	if err := next.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	rootEdges, ok := next.ForwardEdgesBySlot(rootSlot)
	if !ok || len(rootEdges) != 0 { t.Fatalf("root slot outgoing edges = %#v, %v", rootEdges, ok) }
	branchEdges, ok := next.ForwardEdgesBySlot(branchSlot)
	if !ok || len(branchEdges) != 1 || branchEdges[0].To != "source" { t.Fatalf("branch slot outgoing edges = %#v, %v", branchEdges, ok) }
	sourceEdges, ok := next.ReverseEdgesBySlot(sourceSlot)
	if !ok || len(sourceEdges) != 1 || sourceEdges[0].From != "branch" { t.Fatalf("source slot incoming edges = %#v, %v", sourceEdges, ok) }
	branchEdges[0].SourcePath[0] = "caller"
	again, _ := next.ForwardEdgesBySlot(branchSlot)
	if again[0].SourcePath[0] != "new" { t.Fatal("stable-slot adjacency result aliases caller memory") }
	old, _ := base.ForwardEdgesBySlot(rootSlot)
	if len(old) != 1 || old[0].To != "branch" { t.Fatal("edge patch mutated base stable-slot adjacency") }
}

func TestTableLineageGraphIndexTraversalUsesStableSlotsAfterInteriorDeletion(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "middle"}, {From: "middle", To: "source"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	middleSlot, _ := base.StableSlot("middle")
	sourceSlot, _ := base.StableSlot("source")
	deleted, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	if err := deleted.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	rootPosition, _ := deleted.positions["root"]
	result, err := deleted.breadthFirst(context.Background(), rootPosition, false, LineageTraversalOptions{}, nil)
	if err != nil { t.Fatal(err) }
	if len(result.order) != 1 || result.order[0] != rootPosition { t.Fatalf("root traversal crossed removed node: %v", result.order) }
	sourcePosition, _ := deleted.positions["source"]
	reverse, err := deleted.breadthFirst(context.Background(), sourcePosition, true, LineageTraversalOptions{}, nil)
	if err != nil { t.Fatal(err) }
	if len(reverse.order) != 1 || reverse.order[0] != sourcePosition { t.Fatalf("reverse traversal crossed removed node: %v", reverse.order) }
	if _, ok := deleted.DensePositionForSlot(middleSlot); ok { t.Fatal("removed node slot unexpectedly active") }
	if dense, ok := deleted.DensePositionForSlot(sourceSlot); !ok || dense != sourcePosition { t.Fatalf("source slot mapping = %d, %v; want %d", dense, ok, sourcePosition) }
}

func TestTableLineageGraphIndexTraversalUsesStableSlotsAfterAppendAndEdgePatch(t *testing.T) {
	graph := TableLineageGraph{Nodes: []ColumnLineageGraphNode{
		{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "root"},
		{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "middle"},
		{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "source", Terminal: true},
	}}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	removed, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	added, err := removed.ApplyChanges(TableLineageGraphChangeSet{AddedNodes: []ColumnLineageGraphNode{
		{ID: "new", PlanNodeID: "p3", Operation: "Source", Column: "new", Terminal: true},
	}})
	if err != nil { t.Fatal(err) }
	patched, err := added.ApplyChanges(TableLineageGraphChangeSet{AddedEdges: []ColumnLineageGraphEdge{{From: "root", To: "new"}}})
	if err != nil { t.Fatal(err) }
	if err := patched.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	rootPosition, _ := patched.positions["root"]
	result, err := patched.breadthFirst(context.Background(), rootPosition, false, LineageTraversalOptions{}, nil)
	if err != nil { t.Fatal(err) }
	if len(result.order) != 2 { t.Fatalf("stable-slot traversal returned positions %v; want root and new node", result.order) }
	newSlot, _ := patched.StableSlot("new")
	if got, ok := patched.DensePositionForSlot(newSlot); !ok || got != result.order[1] { t.Fatalf("new slot maps to %d, %v; traversal returned %d", got, ok, result.order[1]) }
	batch, err := patched.UpstreamManyWithContext(context.Background(), []string{"root"}, LineageTraversalOptions{})
	if err != nil { t.Fatal(err) }
	if len(batch) != 1 || batch[0].ID != "new" { t.Fatalf("batch traversal after tombstone returned %#v; want only new node", batch) }
	path, found := patched.FindPath("root", "new")
	if !found || len(path) != 2 || path[0].ID != "root" || path[1].ID != "new" {
		t.Fatalf("FindPath after tombstone returned %#v, %v; want root -> new", path, found)
	}
	if _, found := patched.FindPath("root", "source"); found {
		t.Fatal("FindPath crossed a deleted node slot")
	}
	multi, err := patched.UpstreamMultiSourceWithContext(context.Background(), []string{"root"}, LineageTraversalOptions{})
	if err != nil { t.Fatal(err) }
	if len(multi.Nodes) != 1 || multi.Nodes[0].ID != "new" || multi.DepthByNode["new"] != 1 || multi.SourceByNode["new"] != "root" {
		t.Fatalf("multi-source traversal after tombstone returned %#v", multi)
	}
	downstream, err := patched.DownstreamMultiSourceWithContext(context.Background(), []string{"new"}, LineageTraversalOptions{})
	if err != nil { t.Fatal(err) }
	if len(downstream.Nodes) != 1 || downstream.Nodes[0].ID != "root" || downstream.DepthByNode["root"] != 1 {
		t.Fatalf("reverse multi-source traversal after tombstone returned %#v", downstream)
	}
}

func TestTableLineageGraphIndexInteriorDeletionUsesCopyOnWriteAdjacency(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out_a", NodeID: "root_a"}, {OutputName: "out_b", NodeID: "root_b"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source_a", PlanNodeID: "p2", Operation: "Source", Column: "src_a", Terminal: true},
			{ID: "root_b", PlanNodeID: "p3", Operation: "Project", Column: "out_b"},
			{ID: "source_b", PlanNodeID: "p4", Operation: "Source", Column: "src_b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "middle"},
			{From: "middle", To: "source_a"},
			{From: "root_b", To: "source_b"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	unaffectedForward := &base.forward["root_b"][0]
	unaffectedReverse := &base.reverse["source_b"][0]
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) { t.Fatal("deleted graph differs from full rebuild") }
	if !reflect.DeepEqual(next.topological, full.topological) { t.Fatalf("topological order differs: %v vs %v", next.topological, full.topological) }
	if !reflect.DeepEqual(next.topologicalRanks, full.topologicalRanks) { t.Fatal("topological ranks differ from full rebuild") }
	if !reflect.DeepEqual(next.terminalPositions, full.terminalPositions) { t.Fatal("terminal positions differ from full rebuild") }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) { t.Fatal("dependency matrix differs from full rebuild") }
	if err := next.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
	if err := next.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	if &next.forward["root_b"][0] != unaffectedForward || &next.reverse["source_b"][0] != unaffectedReverse {
		t.Fatal("unaffected immutable adjacency buckets were not shared")
	}
	if _, exists := next.forward["root_a"]; exists { t.Fatal("removed node's outgoing bucket remains") }
	if len(next.forward["root_a"]) != 0 { t.Fatal("removed incident edge remains in forward adjacency") }
	if len(base.forward["root_a"]) != 1 || base.forward["root_a"][0].To != "middle" {
		t.Fatal("deletion mutated prior snapshot's adjacency")
	}
	if len(next.Graph().Edges) != 1 || next.Graph().Edges[0].From != "root_b" {
		t.Fatalf("unexpected surviving edges: %#v", next.Graph().Edges)
	}
}

func TestTableLineageGraphIndexMultipleInteriorDeletionsMatchFullRebuild(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "a", PlanNodeID: "p1", Operation: "Transform", Column: "a"},
			{ID: "b", PlanNodeID: "p2", Operation: "Transform", Column: "b"},
			{ID: "c", PlanNodeID: "p3", Operation: "Transform", Column: "c"},
			{ID: "source", PlanNodeID: "p4", Operation: "Source", Column: "src", Terminal: true},
			{ID: "other", PlanNodeID: "p5", Operation: "Source", Column: "other", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "a"}, {From: "root", To: "other"},
			{From: "a", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "source"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"a", "c"}})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.Graph(), full.Graph()) ||
		!reflect.DeepEqual(next.topological, full.topological) ||
		!reflect.DeepEqual(next.topologicalRanks, full.topologicalRanks) ||
		!reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatal("multi-node interior deletion differs from full rebuild")
	}
	if err := next.ValidateStableSlotAdjacency(); err != nil { t.Fatal(err) }
	if err := next.ValidateStableSlotMappings(); err != nil { t.Fatal(err) }
}

func TestTableLineageGraphIndexRandomizedNodeDeletionsMatchFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(6262026))
	for iteration := 0; iteration < 80; iteration++ {
		nodeCount := 8 + rng.Intn(28)
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{
				{OutputName: "out_0", NodeID: "n0"},
				{OutputName: "out_1", NodeID: "n1"},
			},
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for n := 0; n < nodeCount; n++ {
			graph.Nodes[n] = ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", n), PlanNodeID: fmt.Sprintf("p%d", n),
				Operation: "Transform", Column: fmt.Sprintf("c%d", n), Terminal: n%5 == 0,
			}
		}
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(7) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: fmt.Sprintf("n%d", from), To: fmt.Sprintf("n%d", to),
						SourceInputIndex: rng.Intn(3),
					})
				}
			}
		}
		base, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatalf("iteration %d: construct graph: %v", iteration, err) }
		originalSnapshot := base.Graph()
		removed := make([]string, 0)
		for n := 0; n < nodeCount; n++ {
			if rng.Intn(5) == 0 { removed = append(removed, fmt.Sprintf("n%d", n)) }
		}
		if len(removed) == 0 { removed = append(removed, fmt.Sprintf("n%d", rng.Intn(nodeCount))) }
		next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: removed})
		if err != nil { t.Fatalf("iteration %d: remove %v: %v", iteration, removed, err) }
		full, err := NewTableLineageGraphIndex(next.Graph())
		if err != nil { t.Fatalf("iteration %d: full rebuild: %v", iteration, err) }
		if !reflect.DeepEqual(next.Graph(), full.Graph()) ||
			!reflect.DeepEqual(next.topological, full.topological) ||
			!reflect.DeepEqual(next.topologicalRanks, full.topologicalRanks) ||
			!reflect.DeepEqual(next.terminalPositions, full.terminalPositions) ||
			!reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("iteration %d: incremental deletion differs from full rebuild; removed=%v", iteration, removed)
		}
		if err := next.ValidateStableSlotMappings(); err != nil {
			t.Fatalf("iteration %d: slot mapping invariant: %v", iteration, err)
		}
		if err := next.ValidateStableSlotAdjacency(); err != nil {
			t.Fatalf("iteration %d: slot adjacency invariant: %v", iteration, err)
		}
		if !reflect.DeepEqual(base.Graph(), originalSnapshot) {
			t.Fatalf("iteration %d: prior graph snapshot mutated", iteration)
		}
		for _, id := range removed {
			if _, live := next.StableSlot(id); live {
				t.Fatalf("iteration %d: deleted node %q still has a live slot", iteration, id)
			}
		}
	}
}

func TestTableLineageGraphIndexInteriorDeletionRecomputesOnlyAffectedDependencyRows(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "affected", NodeID: "root_a"}, {OutputName: "unaffected", NodeID: "root_b"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "affected"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source_a", PlanNodeID: "p2", Operation: "Source", Column: "src_a", Terminal: true},
			{ID: "root_b", PlanNodeID: "p3", Operation: "Project", Column: "unaffected"},
			{ID: "source_b", PlanNodeID: "p4", Operation: "Source", Column: "src_b", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "middle"}, {From: "middle", To: "source_a"},
			{From: "root_b", To: "source_b"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	next, err := base.ApplyChanges(TableLineageGraphChangeSet{RemovedNodeIDs: []string{"middle"}})
	if err != nil { t.Fatal(err) }
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("selectively recomputed dependency rows differ from full rebuild: %#v vs %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if len(next.dependencyMatrix) != 2 || next.dependencyMatrix[0].OutputName != "affected" || next.dependencyMatrix[1].OutputName != "unaffected" {
		t.Fatalf("dependency rows lost root order: %#v", next.dependencyMatrix)
	}
	if len(next.dependencyMatrix[0].SourceColumns) != 0 {
		t.Fatalf("deleted dependency source remains: %#v", next.dependencyMatrix[0])
	}
	if !reflect.DeepEqual(next.dependencyMatrix[1], base.dependencyMatrix[1]) {
		t.Fatalf("unaffected dependency row changed: %#v vs %#v", next.dependencyMatrix[1], base.dependencyMatrix[1])
	}
}


func TestTableLineageGraphIndexMixedNodeDeletionAndEdgePatchMatchesFullRebuild(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out_a", NodeID: "root_a"},
			{OutputName: "out_b", NodeID: "root_b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root_a", PlanNodeID: "p0", Operation: "Project", Column: "out_a"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source_a", PlanNodeID: "p2", Operation: "Source", Column: "src_a", Terminal: true},
			{ID: "root_b", PlanNodeID: "p3", Operation: "Project", Column: "out_b"},
			{ID: "source_b", PlanNodeID: "p4", Operation: "Source", Column: "src_b", Terminal: true},
			{ID: "source_c", PlanNodeID: "p5", Operation: "Source", Column: "src_c", Terminal: true},
			{ID: "root_c", PlanNodeID: "p6", Operation: "Project", Column: "out_c"},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root_a", To: "middle"},
			{From: "middle", To: "source_a"},
			{From: "root_b", To: "source_b"},
			{From: "root_c", To: "source_a"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create base index: %v", err)
	}
	original := base.Graph()
	unaffectedBucket := base.forward["root_c"]
	middleSlot, ok := base.StableSlot("middle")
	if !ok {
		t.Fatal("middle node has no stable slot")
	}

	next, err := base.ApplyChanges(TableLineageGraphChangeSet{
		RemovedNodeIDs: []string{"middle"},
		RemovedEdges:   []ColumnLineageGraphEdge{{From: "root_b", To: "source_b"}},
		AddedEdges:     []ColumnLineageGraphEdge{{From: "root_a", To: "source_c", SourceInputIndex: 1, SourcePath: []string{"replacement"}}},
	})
	if err != nil {
		t.Fatalf("apply mixed patch: %v", err)
	}
	full, err := NewTableLineageGraphIndex(next.Graph())
	if err != nil {
		t.Fatalf("build full index: %v", err)
	}

	if !reflect.DeepEqual(next.Graph(), full.Graph()) {
		t.Fatal("mixed patch graph differs from full rebuild")
	}
	if !reflect.DeepEqual(next.forward, full.forward) || !reflect.DeepEqual(next.reverse, full.reverse) {
		t.Fatal("mixed patch adjacency differs from full rebuild")
	}
	if !reflect.DeepEqual(next.topological, full.topological) {
		t.Fatalf("mixed patch topological order differs: got %v want %v", next.topological, full.topological)
	}
	if !reflect.DeepEqual(next.topologicalRanks, full.topologicalRanks) {
		t.Fatal("mixed patch topological ranks differ from full rebuild")
	}
	if !reflect.DeepEqual(next.terminalPositions, full.terminalPositions) {
		t.Fatal("mixed patch terminal positions differ from full rebuild")
	}
	if !reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
		t.Fatalf("mixed patch dependency rows differ: got %#v want %#v", next.dependencyMatrix, full.dependencyMatrix)
	}
	if err := next.ValidateStableSlotMappings(); err != nil {
		t.Fatalf("stable-slot mapping invariant: %v", err)
	}
	if err := next.ValidateStableSlotAdjacency(); err != nil {
		t.Fatalf("stable-slot adjacency invariant: %v", err)
	}
	if _, ok := next.StableSlot("middle"); ok {
		t.Fatal("deleted node still has a live stable slot")
	}
	if ids := next.StableSlotIDs(); middleSlot >= len(ids) || ids[middleSlot] != "" {
		t.Fatalf("deleted node slot was not retained as a tombstone: slot=%d ids=%v", middleSlot, ids)
	}
	if !reflect.DeepEqual(base.Graph(), original) {
		t.Fatal("mixed patch mutated the base graph snapshot")
	}
	if len(unaffectedBucket) == 0 || len(next.forward["root_c"]) == 0 || &unaffectedBucket[0] != &next.forward["root_c"][0] {
		t.Fatal("mixed patch did not share an unaffected immutable adjacency bucket")
	}
	if len(base.forward["root_b"]) != 1 || base.forward["root_b"][0].To != "source_b" {
		t.Fatalf("mixed patch mutated base adjacency: %#v", base.forward["root_b"])
	}
}

func TestTableLineageGraphIndexInvalidMixedPatchIsAtomic(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "p0", Operation: "Project", Column: "out"},
			{ID: "middle", PlanNodeID: "p1", Operation: "Transform", Column: "mid"},
			{ID: "source", PlanNodeID: "p2", Operation: "Source", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root", To: "middle"},
			{From: "middle", To: "source"},
		},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil {
		t.Fatalf("create base index: %v", err)
	}
	original := base.Graph()
	_, err = base.ApplyChanges(TableLineageGraphChangeSet{
		RemovedNodeIDs: []string{"middle"},
		AddedEdges:     []ColumnLineageGraphEdge{{From: "root", To: "missing"}},
	})
	if err == nil {
		t.Fatal("expected invalid mixed patch to be rejected")
	}
	if !reflect.DeepEqual(base.Graph(), original) {
		t.Fatal("rejected mixed patch mutated the base graph snapshot")
	}
	if len(base.forward["root"]) != 1 || base.forward["root"][0].To != "middle" {
		t.Fatalf("rejected mixed patch mutated base adjacency: %#v", base.forward["root"])
	}
}


func TestTableLineageGraphIndexRandomizedMultiVersionMixedPatchesMatchFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(6312026))
	for iteration := 0; iteration < 60; iteration++ {
		nodeCount := 12 + rng.Intn(20)
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{
				{OutputName: "out_0", NodeID: "n0"},
				{OutputName: "out_1", NodeID: "n1"},
				{OutputName: "out_2", NodeID: "n2"},
			},
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for n := 0; n < nodeCount; n++ {
			graph.Nodes[n] = ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", n), PlanNodeID: fmt.Sprintf("p%d", n),
				Operation: "Transform", Column: fmt.Sprintf("c%d", n), Terminal: n%4 == 0,
			}
		}
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(8) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: fmt.Sprintf("n%d", from), To: fmt.Sprintf("n%d", to),
						SourceInputIndex: rng.Intn(2),
					})
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatalf("iteration %d: construct graph: %v", iteration, err) }

		for revision := 0; revision < 5; revision++ {
			currentGraph := index.Graph()
			live := make(map[string]struct{}, len(currentGraph.Nodes))
			for _, node := range currentGraph.Nodes { live[node.ID] = struct{}{} }
			if len(currentGraph.Nodes) < 3 { break }

			changes := TableLineageGraphChangeSet{}
			// Every revision removes a live node, forcing the composed mixed path.
			removePosition := rng.Intn(len(currentGraph.Nodes))
			removedID := currentGraph.Nodes[removePosition].ID
			changes.RemovedNodeIDs = []string{removedID}
			delete(live, removedID)

			remainingEdges := make([]ColumnLineageGraphEdge, 0, len(currentGraph.Edges))
			for _, edge := range currentGraph.Edges {
				if _, fromOK := live[edge.From]; !fromOK { continue }
				if _, toOK := live[edge.To]; !toOK { continue }
				remainingEdges = append(remainingEdges, edge)
			}
			if len(remainingEdges) > 0 && rng.Intn(2) == 0 {
				changes.RemovedEdges = append(changes.RemovedEdges, remainingEdges[rng.Intn(len(remainingEdges))])
			}

			// Add an order-preserving edge that is not already present. Node order
			// is topological for this generated DAG, so no cycle can be introduced.
			existing := make(map[string]struct{}, len(remainingEdges)+len(changes.AddedEdges))
			for _, edge := range remainingEdges { existing[tableLineageEdgeKey(edge)] = struct{}{} }
			for from := 0; from < len(currentGraph.Nodes); from++ {
				fromID := currentGraph.Nodes[from].ID
				if _, ok := live[fromID]; !ok { continue }
				for to := from + 1; to < len(currentGraph.Nodes); to++ {
					toID := currentGraph.Nodes[to].ID
					if _, ok := live[toID]; !ok { continue }
					candidate := ColumnLineageGraphEdge{From: fromID, To: toID, SourceInputIndex: 7}
					if _, exists := existing[tableLineageEdgeKey(candidate)]; exists { continue }
					changes.AddedEdges = append(changes.AddedEdges, candidate)
					existing[tableLineageEdgeKey(candidate)] = struct{}{}
					break
				}
				if len(changes.AddedEdges) > 0 { break }
			}
			if len(changes.RemovedEdges) == 0 && len(changes.AddedEdges) == 0 {
				// A deletion-only revision still exercises multi-version state;
				// later revisions will attempt edge edits on the smaller graph.
				next, err := index.ApplyChanges(changes)
				if err != nil { t.Fatalf("iteration %d revision %d: deletion: %v", iteration, revision, err) }
				index = next
			} else {
				next, err := index.ApplyChanges(changes)
				if err != nil {
					t.Fatalf("iteration %d revision %d: mixed patch: %v; changes=%#v", iteration, revision, err, changes)
				}
				index = next
			}

			full, err := NewTableLineageGraphIndex(index.Graph())
			if err != nil { t.Fatalf("iteration %d revision %d: full rebuild: %v", iteration, revision, err) }
			if !reflect.DeepEqual(index.Graph(), full.Graph()) ||
				!reflect.DeepEqual(index.forward, full.forward) ||
				!reflect.DeepEqual(index.reverse, full.reverse) ||
				!reflect.DeepEqual(index.topological, full.topological) ||
				!reflect.DeepEqual(index.topologicalRanks, full.topologicalRanks) ||
				!reflect.DeepEqual(index.terminalPositions, full.terminalPositions) ||
				!reflect.DeepEqual(index.dependencyMatrix, full.dependencyMatrix) {
				t.Fatalf("iteration %d revision %d: incremental snapshot differs from full rebuild", iteration, revision)
			}
			if err := index.ValidateStableSlotMappings(); err != nil {
				t.Fatalf("iteration %d revision %d: slot mapping: %v", iteration, revision, err)
			}
			if err := index.ValidateStableSlotAdjacency(); err != nil {
				t.Fatalf("iteration %d revision %d: slot adjacency: %v", iteration, revision, err)
			}
			if index.StableSlotCount() < len(index.Graph().Nodes) {
				t.Fatalf("iteration %d revision %d: slot count %d below live node count %d",
					iteration, revision, index.StableSlotCount(), len(index.Graph().Nodes))
			}
		}
	}
}


func TestTableLineageGraphIndexRandomizedBackwardEdgeRepairMatchesFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(6322026))
	for iteration := 0; iteration < 100; iteration++ {
		nodeCount := 8 + rng.Intn(25)
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0"}},
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for n := 0; n < nodeCount; n++ {
			graph.Nodes[n] = ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", n), PlanNodeID: fmt.Sprintf("p%d", n),
				Operation: "Transform", Column: fmt.Sprintf("c%d", n), Terminal: n%6 == 0,
			}
		}
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(9) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: fmt.Sprintf("n%d", from), To: fmt.Sprintf("n%d", to),
						SourceInputIndex: rng.Intn(2),
					})
				}
			}
		}
		index, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatalf("iteration %d: construct: %v", iteration, err) }

		inserted := 0
		for revision := 0; revision < 4; revision++ {
			type candidateEdge struct { edge ColumnLineageGraphEdge }
			candidates := make([]candidateEdge, 0)
			existing := make(map[string]struct{}, len(index.graph.Edges))
			for _, edge := range index.graph.Edges { existing[tableLineageEdgeKey(edge)] = struct{}{} }
			for from := range index.graph.Nodes {
				for to := range index.graph.Nodes {
					if from == to || index.topologicalRanks[from] < index.topologicalRanks[to] { continue }
					edge := ColumnLineageGraphEdge{
						From: index.graph.Nodes[from].ID, To: index.graph.Nodes[to].ID,
						SourceInputIndex: 9 + revision,
					}
					if _, exists := existing[tableLineageEdgeKey(edge)]; exists { continue }
					// Adding from -> to is safe iff to cannot already reach from.
					if _, pathExists := index.FindPath(edge.To, edge.From); pathExists { continue }
					candidates = append(candidates, candidateEdge{edge: edge})
				}
			}
			if len(candidates) == 0 { break }
			selected := candidates[rng.Intn(len(candidates))].edge
			oldGraph := index.Graph()
			oldOrder := append([]int(nil), index.topological...)
			next, err := index.ApplyChanges(TableLineageGraphChangeSet{AddedEdges: []ColumnLineageGraphEdge{selected}})
			if err != nil {
				t.Fatalf("iteration %d revision %d: insert %s -> %s: %v",
					iteration, revision, selected.From, selected.To, err)
			}
			if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
				t.Fatalf("iteration %d revision %d: repaired order is invalid: %v", iteration, revision, next.topological)
			}
			full, err := NewTableLineageGraphIndex(next.Graph())
			if err != nil { t.Fatalf("iteration %d revision %d: full rebuild: %v", iteration, revision, err) }
			if !reflect.DeepEqual(next.forward, full.forward) ||
				!reflect.DeepEqual(next.reverse, full.reverse) ||
				!reflect.DeepEqual(next.topologicalRanks, buildTableLineageTopologicalRanks(next.topological, len(next.graph.Nodes))) ||
				!reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
				t.Fatalf("iteration %d revision %d: incremental edge repair differs from rebuilt indexes", iteration, revision)
			}
			if !reflect.DeepEqual(index.Graph(), oldGraph) || !reflect.DeepEqual(index.topological, oldOrder) {
				t.Fatalf("iteration %d revision %d: prior immutable version was mutated", iteration, revision)
			}
			index = next
			inserted++
		}
		if inserted == 0 {
			t.Fatalf("iteration %d: generator did not find a valid backward edge", iteration)
		}
	}
}


func TestTableLineageGraphIndexRandomizedBatchedBackwardEdgesMatchFullRebuild(t *testing.T) {
	rng := rand.New(rand.NewSource(6332026))
	for iteration := 0; iteration < 80; iteration++ {
		nodeCount := 10 + rng.Intn(23)
		graph := TableLineageGraph{
			Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0"}},
			Nodes: make([]ColumnLineageGraphNode, nodeCount),
		}
		for n := 0; n < nodeCount; n++ {
			graph.Nodes[n] = ColumnLineageGraphNode{
				ID: fmt.Sprintf("n%d", n), PlanNodeID: fmt.Sprintf("p%d", n),
				Operation: "Transform", Column: fmt.Sprintf("c%d", n), Terminal: n%5 == 0,
			}
		}
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(10) == 0 {
					graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
						From: fmt.Sprintf("n%d", from), To: fmt.Sprintf("n%d", to),
						SourceInputIndex: rng.Intn(3),
					})
				}
			}
		}
		base, err := NewTableLineageGraphIndex(graph)
		if err != nil { t.Fatalf("iteration %d: construct: %v", iteration, err) }

		// Build a valid batch against a private evolving index. Some later edges
		// may become forward edges after earlier repairs; all are still applied
		// together to the original snapshot below.
		probe := base
		batch := make([]ColumnLineageGraphEdge, 0, 5)
		for attempt := 0; attempt < 30 && len(batch) < 5; attempt++ {
			from := rng.Intn(nodeCount)
			to := rng.Intn(nodeCount)
			if from == to || probe.topologicalRanks[from] < probe.topologicalRanks[to] {
				continue
			}
			edge := ColumnLineageGraphEdge{
				From: probe.graph.Nodes[from].ID, To: probe.graph.Nodes[to].ID,
				SourceInputIndex: 20 + len(batch),
			}
			if _, exists := probe.FindPath(edge.To, edge.From); exists { continue }
			next, applyErr := probe.ApplyChanges(TableLineageGraphChangeSet{AddedEdges: []ColumnLineageGraphEdge{edge}})
			if applyErr != nil { continue }
			probe = next
			batch = append(batch, edge)
		}
		if len(batch) < 2 {
			t.Fatalf("iteration %d: could not generate a multi-edge backward batch", iteration)
		}

		next, err := base.ApplyChanges(TableLineageGraphChangeSet{AddedEdges: batch})
		if err != nil { t.Fatalf("iteration %d: apply batch: %v; edges=%#v", iteration, err, batch) }
		full, err := NewTableLineageGraphIndex(next.Graph())
		if err != nil { t.Fatalf("iteration %d: rebuild: %v", iteration, err) }
		if !isValidTableLineageTopologicalOrder(next.topological, next.graph.Nodes, next.forward, next.positions) {
			t.Fatalf("iteration %d: batched topological order invalid: %v", iteration, next.topological)
		}
		if !reflect.DeepEqual(next.Graph(), full.Graph()) ||
			!reflect.DeepEqual(next.forward, full.forward) ||
			!reflect.DeepEqual(next.reverse, full.reverse) ||
			!reflect.DeepEqual(next.topological, full.topological) ||
			!reflect.DeepEqual(next.topologicalRanks, full.topologicalRanks) ||
			!reflect.DeepEqual(next.terminalPositions, full.terminalPositions) ||
			!reflect.DeepEqual(next.dependencyMatrix, full.dependencyMatrix) {
			t.Fatalf("iteration %d: batched backward-edge patch differs from full rebuild", iteration)
		}
		if !reflect.DeepEqual(base.Graph(), graph) {
			t.Fatalf("iteration %d: applying batch mutated original graph snapshot", iteration)
		}
	}
}

func TestTableLineageGraphIndexMixedBatchCycleRejectionIsAtomic(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "a"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "a", PlanNodeID: "a", Operation: "Project", Column: "a"},
			{ID: "b", PlanNodeID: "b", Operation: "Transform", Column: "b"},
			{ID: "c", PlanNodeID: "c", Operation: "Source", Column: "c", Terminal: true},
			{ID: "d", PlanNodeID: "d", Operation: "Source", Column: "d", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "a", To: "b"}, {From: "b", To: "c"}},
	}
	base, err := NewTableLineageGraphIndex(graph)
	if err != nil { t.Fatal(err) }
	beforeGraph := base.Graph()
	beforeForward := base.forward
	beforeReverse := base.reverse
	beforeOrder := append([]int(nil), base.topological...)
	_, err = base.ApplyChanges(TableLineageGraphChangeSet{
		AddedEdges: []ColumnLineageGraphEdge{
			{From: "a", To: "d", SourceInputIndex: 1},
			{From: "c", To: "a", SourceInputIndex: 2},
		},
	})
	if err == nil { t.Fatal("expected cycle-producing batch to be rejected") }
	if !reflect.DeepEqual(base.Graph(), beforeGraph) ||
		!reflect.DeepEqual(base.forward, beforeForward) ||
		!reflect.DeepEqual(base.reverse, beforeReverse) ||
		!reflect.DeepEqual(base.topological, beforeOrder) {
		t.Fatal("rejected batch mutated the original immutable snapshot")
	}
}


func TestRepairTableLineageTopologicalOrderCopiesWorkingStateOnceWithoutMutatingInputs(t *testing.T) {
	nodes := []ColumnLineageGraphNode{
		{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"},
	}
	positions := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}
	order := []int{0, 1, 2, 3}
	ranks := []int{0, 1, 2, 3}
	added := []ColumnLineageGraphEdge{
		{From: "d", To: "b"},
		{From: "c", To: "a"},
	}
	forward := map[string][]ColumnLineageGraphEdge{
		"d": {added[0]},
		"c": {added[1]},
	}
	reverse := map[string][]ColumnLineageGraphEdge{
		"b": {added[0]},
		"a": {added[1]},
	}
	originalOrder := append([]int(nil), order...)
	originalRanks := append([]int(nil), ranks...)

	repaired, repairedRanks, ok := repairTableLineageTopologicalOrder(
		order, ranks, added, nodes, forward, reverse, positions,
	)
	if !ok {
		t.Fatal("expected backward-edge batch to be repaired")
	}
	if !isValidTableLineageTopologicalOrder(repaired, nodes, forward, positions) {
		t.Fatalf("repaired order is invalid: %v", repaired)
	}
	if !reflect.DeepEqual(repairedRanks, buildTableLineageTopologicalRanks(repaired, len(nodes))) {
		t.Fatalf("repaired ranks do not match order: order=%v ranks=%v", repaired, repairedRanks)
	}
	if !reflect.DeepEqual(order, originalOrder) || !reflect.DeepEqual(ranks, originalRanks) {
		t.Fatal("repair mutated caller-owned order or rank slices")
	}
}


func TestRepairTableLineageTopologicalOrderRejectsCycleDuringBackwardTraversal(t *testing.T) {
	nodes := []ColumnLineageGraphNode{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}
	positions := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3}
	order := []int{0, 1, 2, 3}
	ranks := []int{0, 1, 2, 3}
	// Existing path b -> c -> d combined with the candidate d -> b forms a
	// cycle. The forward traversal from b and backward traversal from d meet.
	added := []ColumnLineageGraphEdge{{From: "d", To: "b"}}
	forward := map[string][]ColumnLineageGraphEdge{
		"b": {{From: "b", To: "c"}},
		"c": {{From: "c", To: "d"}},
		"d": {added[0]},
	}
	reverse := map[string][]ColumnLineageGraphEdge{
		"c": {{From: "b", To: "c"}},
		"d": {{From: "c", To: "d"}},
		"b": {added[0]},
	}

	if repaired, repairedRanks, ok := repairTableLineageTopologicalOrder(
		order, ranks, added, nodes, forward, reverse, positions,
	); ok {
		t.Fatalf("expected cycle rejection, got order=%v ranks=%v", repaired, repairedRanks)
	}
	if !reflect.DeepEqual(order, []int{0, 1, 2, 3}) || !reflect.DeepEqual(ranks, []int{0, 1, 2, 3}) {
		t.Fatal("cycle rejection mutated caller-owned topology")
	}
}

func TestRepairTableLineageTopologicalOrderReusesEpochAcrossForwardEdges(t *testing.T) {
	nodes := []ColumnLineageGraphNode{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}}
	positions := map[string]int{"a": 0, "b": 1, "c": 2, "d": 3, "e": 4}
	order := []int{0, 1, 2, 3, 4}
	ranks := []int{0, 1, 2, 3, 4}
	// Both edges are backward in the original order and are valid together.
	added := []ColumnLineageGraphEdge{
		{From: "e", To: "b"},
		{From: "d", To: "a"},
	}
	forward := map[string][]ColumnLineageGraphEdge{
		"e": {added[0]},
		"d": {added[1]},
	}
	reverse := map[string][]ColumnLineageGraphEdge{
		"b": {added[0]},
		"a": {added[1]},
	}

	repaired, repairedRanks, ok := repairTableLineageTopologicalOrder(
		order, ranks, added, nodes, forward, reverse, positions,
	)
	if !ok {
		t.Fatal("expected independent backward edges to be repaired")
	}
	if !isValidTableLineageTopologicalOrder(repaired, nodes, forward, positions) {
		t.Fatalf("repaired order is invalid: %v", repaired)
	}
	if !reflect.DeepEqual(repairedRanks, buildTableLineageTopologicalRanks(repaired, len(nodes))) {
		t.Fatalf("rank map does not match repaired order: order=%v ranks=%v", repaired, repairedRanks)
	}
}


func TestRepairTableLineageTopologicalOrderRandomizedBatchesMatchKahn(t *testing.T) {
	rng := rand.New(rand.NewSource(6352026))
	for iteration := 0; iteration < 120; iteration++ {
		nodeCount := 8 + rng.Intn(25)
		nodes := make([]ColumnLineageGraphNode, nodeCount)
		positions := make(map[string]int, nodeCount)
		order := make([]int, nodeCount)
		ranks := make([]int, nodeCount)
		for n := range nodes {
			id := fmt.Sprintf("n%d", n)
			nodes[n] = ColumnLineageGraphNode{ID: id}
			positions[id] = n
			order[n], ranks[n] = n, n
		}
		forward := make(map[string][]ColumnLineageGraphEdge)
		reverse := make(map[string][]ColumnLineageGraphEdge)
		for from := 0; from < nodeCount; from++ {
			for to := from + 1; to < nodeCount; to++ {
				if rng.Intn(8) != 0 {
					continue
				}
				edge := ColumnLineageGraphEdge{From: nodes[from].ID, To: nodes[to].ID}
				forward[edge.From] = append(forward[edge.From], edge)
				reverse[edge.To] = append(reverse[edge.To], edge)
			}
		}

		added := make([]ColumnLineageGraphEdge, 0, 5)
		probeOrder := append([]int(nil), order...)
		probeRanks := append([]int(nil), ranks...)
		probeForward := make(map[string][]ColumnLineageGraphEdge, len(forward))
		probeReverse := make(map[string][]ColumnLineageGraphEdge, len(reverse))
		for id, edges := range forward { probeForward[id] = append([]ColumnLineageGraphEdge(nil), edges...) }
		for id, edges := range reverse { probeReverse[id] = append([]ColumnLineageGraphEdge(nil), edges...) }
		for attempt := 0; attempt < 80 && len(added) < 5; attempt++ {
			from, to := rng.Intn(nodeCount), rng.Intn(nodeCount)
			if from == to || probeRanks[from] < probeRanks[to] {
				continue
			}
			edge := ColumnLineageGraphEdge{From: nodes[from].ID, To: nodes[to].ID}
			// A candidate is safe only when its target cannot already reach
			// its source in the evolving probe graph.
			seen := map[string]struct{}{edge.To: {}}
			queue := []string{edge.To}
			reachesFrom := false
			for head := 0; head < len(queue) && !reachesFrom; head++ {
				for _, next := range probeForward[queue[head]] {
					if next.To == edge.From { reachesFrom = true; break }
					if _, visited := seen[next.To]; visited { continue }
					seen[next.To] = struct{}{}
					queue = append(queue, next.To)
				}
			}
			if reachesFrom { continue }
			probeForward[edge.From] = append(probeForward[edge.From], edge)
			probeReverse[edge.To] = append(probeReverse[edge.To], edge)
			nextOrder, nextRanks, ok := repairTableLineageTopologicalOrder(
				probeOrder, probeRanks, []ColumnLineageGraphEdge{edge}, nodes,
				probeForward, probeReverse, positions,
			)
			if !ok {
				t.Fatalf("iteration %d: valid probe edge %s -> %s rejected", iteration, edge.From, edge.To)
			}
			probeOrder, probeRanks = nextOrder, nextRanks
			added = append(added, edge)
		}
		if len(added) < 2 {
			t.Fatalf("iteration %d: could not construct a multi-edge batch", iteration)
		}

		batchForward := make(map[string][]ColumnLineageGraphEdge, len(forward))
		batchReverse := make(map[string][]ColumnLineageGraphEdge, len(reverse))
		for id, edges := range forward { batchForward[id] = append([]ColumnLineageGraphEdge(nil), edges...) }
		for id, edges := range reverse { batchReverse[id] = append([]ColumnLineageGraphEdge(nil), edges...) }
		for _, edge := range added {
			batchForward[edge.From] = append(batchForward[edge.From], edge)
			batchReverse[edge.To] = append(batchReverse[edge.To], edge)
		}
		repaired, repairedRanks, ok := repairTableLineageTopologicalOrder(
			order, ranks, added, nodes, batchForward, batchReverse, positions,
		)
		if !ok {
			t.Fatalf("iteration %d: batch repair rejected generated acyclic batch", iteration)
		}
		if !isValidTableLineageTopologicalOrder(repaired, nodes, batchForward, positions) {
			t.Fatalf("iteration %d: repaired order is invalid: %v", iteration, repaired)
		}
		if !reflect.DeepEqual(repairedRanks, buildTableLineageTopologicalRanks(repaired, nodeCount)) {
			t.Fatalf("iteration %d: repaired ranks do not match order", iteration)
		}
		kahn := buildTableLineageTopologicalOrder(nodes, batchForward, positions)
		if len(kahn) != nodeCount {
			t.Fatalf("iteration %d: generated batch unexpectedly contains a cycle", iteration)
		}
		if !reflect.DeepEqual(repaired, kahn) {
			// A valid topological order need not be byte-for-byte identical to
			// Kahn's stable order. Validate both against every edge instead.
			if !isValidTableLineageTopologicalOrder(kahn, nodes, batchForward, positions) {
				t.Fatalf("iteration %d: Kahn reference order is invalid", iteration)
			}
		}
	}
}


func TestRepairTableLineageTopologicalOrderRejectsInvalidPositionAndRankBounds(t *testing.T) {
	nodes := []ColumnLineageGraphNode{{ID: "a"}, {ID: "b"}}
	order := []int{0, 1}
	ranks := []int{0, 1}
	added := []ColumnLineageGraphEdge{{From: "b", To: "a"}}
	forward := map[string][]ColumnLineageGraphEdge{"b": {added[0]}}
	reverse := map[string][]ColumnLineageGraphEdge{"a": {added[0]}}

	tests := []struct {
		name      string
		positions map[string]int
		ranks     []int
	}{
		{name: "negative source position", positions: map[string]int{"a": 0, "b": -1}, ranks: ranks},
		{name: "negative target position", positions: map[string]int{"a": -1, "b": 1}, ranks: ranks},
		{name: "negative source rank", positions: map[string]int{"a": 0, "b": 1}, ranks: []int{0, -1}},
		{name: "out of range source rank", positions: map[string]int{"a": 0, "b": 1}, ranks: []int{0, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if repaired, repairedRanks, ok := repairTableLineageTopologicalOrder(
				order, tt.ranks, added, nodes, forward, reverse, tt.positions,
			); ok {
				t.Fatalf("expected invalid topology metadata to be rejected, got order=%v ranks=%v", repaired, repairedRanks)
			}
		})
	}
}

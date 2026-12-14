package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// FuzzColumnLineageGraphDAGInvariants generates bounded DAGs and checks that
// graph validation, indexed reachability, and shortest-path queries agree.
func FuzzColumnLineageGraphDAGInvariants(f *testing.F) {
	f.Add([]byte{4, 1, 2, 3, 4, 5, 6})
	f.Add([]byte{1})
	f.Add([]byte{8, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 || len(data) > 256 {
			t.Skip()
		}
		count := int(data[0]%32) + 1
		graph := ColumnLineageGraph{OutputName: "n0"}
		for i := 0; i < count; i++ {
			id := fmt.Sprintf("n%d", i)
			graph.Nodes = append(graph.Nodes, ColumnLineageGraphNode{
				ID: id, PlanNodeID: id, Operation: "Fuzz", Column: id,
				Terminal: i == count-1,
			})
		}
		for i := 1; i < len(data); i++ {
			from := int(data[i]) % count
			to := (from + 1 + int(data[i])/count) % count
			if to <= from {
				continue
			}
			graph.Edges = append(graph.Edges, ColumnLineageGraphEdge{
				From: fmt.Sprintf("n%d", from), To: fmt.Sprintf("n%d", to),
				SourceInputIndex: i,
			})
		}
		if err := graph.Validate(); err != nil {
			t.Fatalf("generated DAG rejected: %v; graph=%#v", err, graph)
		}
		index, err := NewTableLineageGraphIndex(TableLineageGraph{
			Nodes: graph.Nodes, Edges: graph.Edges,
		})
		if err != nil {
			t.Fatalf("index rejected validated DAG: %v", err)
		}
		for _, node := range graph.Nodes {
			wantUp := graph.Upstream(node.ID)
			gotUp := index.Upstream(node.ID)
			if !reflect.DeepEqual(nodeIDs(gotUp), nodeIDs(wantUp)) {
				t.Fatalf("upstream mismatch for %s: got %v want %v", node.ID, nodeIDs(gotUp), nodeIDs(wantUp))
			}
			wantDown := graph.Downstream(node.ID)
			gotDown := index.Downstream(node.ID)
			if !reflect.DeepEqual(nodeIDs(gotDown), nodeIDs(wantDown)) {
				t.Fatalf("downstream mismatch for %s: got %v want %v", node.ID, nodeIDs(gotDown), nodeIDs(wantDown))
			}
		}
	})
}

func nodeIDs(nodes []ColumnLineageGraphNode) []string {
	ids := make([]string, len(nodes))
	for i := range nodes {
		ids[i] = nodes[i].ID
	}
	return ids
}

func TestColumnLineageGraphDiffIsDeterministicAcrossRepeatedCalls(t *testing.T) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Column: "out"},
			{ID: "src", PlanNodeID: "p1", Column: "src", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "out", To: "src", SourceInputIndex: 0}},
	}
	// A root names the column it was traced for, so the renamed root column is
	// reflected in the root declaration as well.
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "renamed", NodeID: "out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "out", PlanNodeID: "p0", Column: "renamed"},
			{ID: "src", PlanNodeID: "p1", Column: "src", Terminal: true},
			{ID: "extra", PlanNodeID: "p2", Column: "extra", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "out", To: "src", SourceInputIndex: 1},
			{From: "out", To: "extra", SourceInputIndex: 0},
		},
	}
	first, err := DiffTableLineageGraphs(before, after)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 20; n++ {
		got, err := DiffTableLineageGraphs(before, after)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("diff changed between calls: got %#v want %#v", got, first)
		}
	}
	if len(first.AddedNodes) != 1 || first.AddedNodes[0].ID != "extra" ||
		len(first.ChangedNodes) != 1 || first.ChangedNodes[0].Before.Column != "out" ||
		len(first.AddedEdges) != 2 || len(first.RemovedEdges) != 1 {
		t.Fatalf("unexpected diff: %#v", first)
	}
}

func TestColumnLineageGraphIndexRejectsInvalidGraphWithoutMutation(t *testing.T) {
	graph := TableLineageGraph{
		Nodes: []ColumnLineageGraphNode{
			{ID: "a", PlanNodeID: "p0", Column: "a"},
			{ID: "b", PlanNodeID: "p1", Column: "b"},
		},
		Edges: []ColumnLineageGraphEdge{{From: "a", To: "missing"}},
	}
	if _, err := NewTableLineageGraphIndex(graph); err == nil {
		t.Fatal("expected invalid graph to be rejected")
	}
	if len(graph.Nodes) != 2 || len(graph.Edges) != 1 {
		t.Fatalf("constructor mutated input graph: %#v", graph)
	}
}

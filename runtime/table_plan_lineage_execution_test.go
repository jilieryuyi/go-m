package runtime

import (
	"context"
	"errors"
	"testing"
)

func tablePlanLineageFixture() (TablePlanNode, TableLineageGraph, TableLineageGraphRevisionExecutionPlan) {
	root := TablePlanNode{
		ID: "n0", Operation: "Project", OutputColumns: []string{"out"},
		Children: []TablePlanNode{{ID: "n0.0", Operation: "Materialized", OutputColumns: []string{"source"}}},
	}
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "n0::out"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "n0::out", PlanNodeID: "n0", Operation: "Project", Column: "out"},
			{ID: "n0.0::source", PlanNodeID: "n0.0", Operation: "Materialized", Column: "source", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "n0::out", To: "n0.0::source", SourceInputIndex: 0}},
	}
	plan := TableLineageGraphRevisionExecutionPlan{
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "n0::out"}, {NodeID: "n0.0::source"}},
	}
	return root, graph, plan
}

func TestBuildTablePlanLineageExecutionIndexMapsNodesAndDetachesSnapshots(t *testing.T) {
	root, graph, _ := tablePlanLineageFixture()
	index, err := BuildTablePlanLineageExecutionIndex(root, graph)
	if err != nil {
		t.Fatal(err)
	}
	if got := index.PlanNodesByID["n0::"]; got.ID != "" {
		t.Fatalf("unexpected phantom plan node: %#v", got)
	}
	if got := index.PlanNodesByID["n0"].Operation; got != "Project" {
		t.Fatalf("root operation = %q", got)
	}
	if got := index.NodeIDsByPlanNodeID["n0"]; len(got) != 1 || got[0] != "n0::out" {
		t.Fatalf("root lineage IDs = %v", got)
	}
	index.PlanNodesByID["n0"].OutputColumns[0] = "mutated"
	index.LineageNodesByID["n0::out"].Column = "mutated"
	if root.OutputColumns[0] != "out" || graph.Nodes[0].Column != "out" {
		t.Fatal("index mutation escaped into source snapshots")
	}
}

func TestBuildTablePlanLineageExecutionIndexRejectsMismatchedPlanNode(t *testing.T) {
	root, graph, _ := tablePlanLineageFixture()
	graph.Nodes[0].Operation = "Filter"
	if _, err := BuildTablePlanLineageExecutionIndex(root, graph); err == nil {
		t.Fatal("expected operation mismatch")
	}

	root, graph, _ = tablePlanLineageFixture()
	graph.Nodes[0].PlanNodeID = "missing"
	if _, err := BuildTablePlanLineageExecutionIndex(root, graph); err == nil {
		t.Fatal("expected unknown plan node")
	}

	root, graph, _ = tablePlanLineageFixture()
	graph.Nodes[0].Column = "missing"
	if _, err := BuildTablePlanLineageExecutionIndex(root, graph); err == nil {
		t.Fatal("expected absent output column")
	}
}

func TestExecuteTablePlanLineageRevisionPassesOwningPlanNode(t *testing.T) {
	root, graph, plan := tablePlanLineageFixture()
	result, err := ExecuteTablePlanLineageRevision(context.Background(), root, graph, plan, 1,
		func(_ context.Context, operator TablePlanNode, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			if operator.ID != node.PlanNodeID || operator.Operation != node.Operation {
				t.Fatalf("operator %#v does not own lineage node %#v", operator, node)
			}
			if node.ID == "n0::out" && inputs["n0.0::source"] != "source-value" {
				t.Fatalf("project inputs = %#v", inputs)
			}
			return node.Column + "-value", nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if result.Values["n0::out"] != "out-value" || result.Values["n0.0::source"] != "source-value" {
		t.Fatalf("result values = %#v", result.Values)
	}
}

func TestExecuteTablePlanLineageRevisionWithCachePublishesAfterSuccess(t *testing.T) {
	root, graph, plan := tablePlanLineageFixture()
	cache := NewMemoryTableLineageResultCache()
	result, err := ExecuteTablePlanLineageRevisionWithCache(
		context.Background(), root, graph, plan, "snapshot-a", cache, 2,
		func(_ context.Context, operator TablePlanNode, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			return operator.Operation + ":" + node.Column, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	index, err := BuildTableLineageGraphReuseIndex(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, decision := range plan.Recompute {
		key, err := TableLineageResultCacheKey(index.NodeFingerprints[decision.NodeID], "snapshot-a")
		if err != nil {
			t.Fatal(err)
		}
		if value, ok := cache.Get(key); !ok || value != result.Values[decision.NodeID] {
			t.Fatalf("cache lookup for %q = %#v, %v", decision.NodeID, value, ok)
		}
	}
}

func TestExecuteTablePlanLineageRevisionRejectsNilEvaluator(t *testing.T) {
	root, graph, plan := tablePlanLineageFixture()
	_, err := ExecuteTablePlanLineageRevision(context.Background(), root, graph, plan, 1, nil)
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected nil evaluator error: %v", err)
	}
}

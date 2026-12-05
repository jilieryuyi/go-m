package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func lineageRevisionRunnerFixture() TableLineageGraph {
	return TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "leaf", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "leaf", SourceInputIndex: 0}},
	}
}

func TestRunTableLineageGraphRevisionExecutesAndCachesCompleteRevision(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	cache := NewMemoryTableLineageResultCache()
	var calls atomic.Int32
	first, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "snapshot-v1", cache, 2,
		func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			calls.Add(1)
			if node.ID == "leaf" {
				return "leaf-value", nil
			}
			if inputs["leaf"] != "leaf-value" {
				return nil, errors.New("root did not receive its leaf dependency")
			}
			return "root-value", nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || len(first.Plan.Recompute) != 2 || len(first.Plan.Reusable) != 0 {
		t.Fatalf("unexpected initial run: calls=%d plan=%#v", calls.Load(), first.Plan)
	}
	if stats := cache.Stats(); stats.Entries != 2 || stats.Writes != 2 {
		t.Fatalf("initial cache stats = %#v", stats)
	}

	calls.Store(0)
	second, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "snapshot-v1", cache, 2,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			calls.Add(1)
			return nil, errors.New("cached node should not execute")
		})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 || len(second.Plan.Recompute) != 0 || len(second.Plan.Reusable) != 2 {
		t.Fatalf("second run did not fully reuse cache: calls=%d plan=%#v", calls.Load(), second.Plan)
	}
	if second.Execution.Values["root"] != "root-value" || second.Execution.Values["leaf"] != "leaf-value" {
		t.Fatalf("second execution values = %#v", second.Execution.Values)
	}
}

func TestRunTableLineageGraphRevisionDoesNotPublishFailedExecution(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	cache := NewMemoryTableLineageResultCache()
	wantErr := errors.New("source evaluation failed")
	_, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "snapshot-v1", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			if node.ID == "leaf" {
				return nil, wantErr
			}
			return "unexpected", nil
		})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped evaluator error", err)
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("failed run published cache values: %#v", stats)
	}
}

func TestRunTableLineageGraphRevisionRejectsMissingDependenciesBeforeExecution(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	called := false
	_, err := RunTableLineageGraphRevision(context.Background(), TableLineageGraph{}, TableLineageGraph{}, "snapshot-v1", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		})
	if err == nil {
		t.Fatal("expected invalid graph error")
	}
	if called {
		t.Fatal("evaluator ran for invalid graph")
	}
}

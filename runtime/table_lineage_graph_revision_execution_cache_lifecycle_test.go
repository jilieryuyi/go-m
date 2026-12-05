package runtime

import (
	"context"
	"errors"
	"testing"
)

func revisionCacheLifecycleGraphs() (TableLineageGraph, TableLineageGraph) {
	before := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "old-leaf", PlanNodeID: "source-old", Operation: "Source", Column: "old", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "old-leaf", SourceInputIndex: 0}},
	}
	after := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "new-leaf", PlanNodeID: "source-new", Operation: "Source", Column: "new", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "new-leaf", SourceInputIndex: 0}},
	}
	return before, after
}

func TestExecuteRevisionWithCacheCleanupPublishesBeforePurgingOldEntries(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for i, key := range oldKeys { cache.Set(key, "old-value-"+string(rune('a'+i))) }
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }

	result, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, after, plan, "ctx", cache, 2,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			return "new:"+node.ID, nil
		}, "revision_committed",
	)
	if err != nil { t.Fatal(err) }
	if len(result.Values) != len(after.Nodes) { t.Fatalf("result values = %d", len(result.Values)) }
	if cleanup.Requested != 2 || cleanup.Removed != 2 || cleanup.Reason != "revision_committed" {
		t.Fatalf("unexpected cleanup report: %#v", cleanup)
	}
	for _, key := range oldKeys {
		if _, ok := cache.Get(key); ok { t.Fatalf("obsolete cache key %q survived cleanup", key) }
	}
	newKeys, err := TableLineageGraphNodeResultCacheKeys(after, []string{"root", "new-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range newKeys {
		if _, ok := cache.Get(key); !ok { t.Fatalf("new revision cache key %q was not published", key) }
	}
}

func TestExecuteRevisionWithCacheCleanupPreservesOldEntriesOnFailure(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { cache.Set(key, "old-value") }
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }
	wantErr := errors.New("revision evaluation failed")

	_, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, after, plan, "ctx", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			if node.ID == "new-leaf" { return nil, wantErr }
			return "new:"+node.ID, nil
		}, "revision_committed",
	)
	if !errors.Is(err, wantErr) { t.Fatalf("error = %v, want evaluation error", err) }
	if cleanup.Requested != 0 || cleanup.Removed != 0 { t.Fatalf("failed execution must not clean old entries: %#v", cleanup) }
	for _, key := range oldKeys {
		if value, ok := cache.Get(key); !ok || value != "old-value" {
			t.Fatalf("old snapshot cache not preserved: %v, %v", value, ok)
		}
	}
	if stats := cache.Stats(); stats.Entries != len(oldKeys) { t.Fatalf("failed execution changed cache size: %#v", stats) }
}

func TestExecuteRevisionWithCacheCleanupValidatesSnapshotsBeforeEvaluation(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	invalid := after
	invalid.Nodes = append(invalid.Nodes, ColumnLineageGraphNode{ID: "broken"})
	cache := NewMemoryTableLineageResultCache()
	called := false
	_, _, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, invalid, TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx"},
		"ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) { called = true; return nil, nil },
		"revision_committed",
	)
	if err == nil { t.Fatal("expected invalid final snapshot error") }
	if called { t.Fatal("evaluator ran before both snapshots were validated") }
	if cache.Stats().Entries != 0 { t.Fatalf("invalid snapshot mutated cache: %#v", cache.Stats()) }
}

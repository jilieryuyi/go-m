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
	if stats := cache.Stats(); stats.Entries != uint64(len(oldKeys)) { t.Fatalf("failed execution changed cache size: %#v", stats) }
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


type failingBatchLineageCache struct {
	*MemoryTableLineageResultCache
	publishErr error
}

func (c *failingBatchLineageCache) SetMany(entries []TableLineageCacheEntry) error {
	return c.publishErr
}

func (c *failingBatchLineageCache) SetManyForRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry) error {
	return c.publishErr
}

func TestExecuteRevisionWithCacheCleanupPreservesOldEntriesOnBatchPublishFailure(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	base := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { base.Set(key, "old-value") }
	wantErr := errors.New("atomic batch publish rejected")
	cache := &failingBatchLineageCache{MemoryTableLineageResultCache: base, publishErr: wantErr}
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }

	_, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, after, plan, "ctx", cache, 2,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) { return "new:"+node.ID, nil },
		"revision_committed",
	)
	if !errors.Is(err, wantErr) { t.Fatalf("error = %v, want batch publication error", err) }
	if cleanup.Requested != 0 || cleanup.Removed != 0 { t.Fatalf("cleanup ran after failed publication: %#v", cleanup) }
	for _, key := range oldKeys {
		if value, ok := cache.Get(key); !ok || value != "old-value" {
			t.Fatalf("old cache entry lost after publication failure: %v, %v", value, ok)
		}
	}
	if stats := cache.Stats(); stats.Entries != uint64(len(oldKeys)) { t.Fatalf("failed batch changed cache entries: %#v", stats) }
}

func TestExecuteRevisionWithCacheCleanupCancellationPreservesOldEntries(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { cache.Set(key, "old-value") }
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	_, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		ctx, before, after, plan, "ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return "unexpected", nil
		},
		"revision_committed",
	)
	if !errors.Is(err, context.Canceled) { t.Fatalf("error = %v, want context.Canceled", err) }
	if called { t.Fatal("evaluator ran after context was already cancelled") }
	if cleanup.Requested != 0 || cleanup.Removed != 0 { t.Fatalf("cleanup ran after cancellation: %#v", cleanup) }
	for _, key := range oldKeys {
		if value, ok := cache.Get(key); !ok || value != "old-value" {
			t.Fatalf("old cache entry lost after cancellation: %v, %v", value, ok)
		}
	}
}


func TestExecuteRevisionWithCacheCleanupRejectsTypedNilCache(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	var cache *MemoryTableLineageResultCache
	called := false
	_, _, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, after, TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx"},
		"ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		},
		"revision_committed",
	)
	if err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
	if called {
		t.Fatal("evaluator must not run with a typed-nil cache")
	}
}


func TestExecuteRevisionWithCacheCleanupCancellationDuringEvaluationPreservesSnapshot(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { cache.Set(key, "old-snapshot") }
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	_, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		ctx, before, after, plan, "ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			calls++
			cancel()
			return "late-success", nil
		},
		"revision_committed",
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("evaluator calls = %d, want 1", calls)
	}
	if cleanup.Requested != 0 || cleanup.Removed != 0 {
		t.Fatalf("cleanup ran for cancelled execution: %#v", cleanup)
	}
	for _, key := range oldKeys {
		if value, ok := cache.Get(key); !ok || value != "old-snapshot" {
			t.Fatalf("old snapshot changed after cancellation: %v, %v", value, ok)
		}
	}
	if stats := cache.Stats(); stats.Entries != uint64(len(oldKeys)) {
		t.Fatalf("cancelled execution published new entries: %#v", stats)
	}
}


func TestInvalidateRemovedRevisionNodesRejectsStaleCleanupGeneration(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { cache.Set(key, "old-snapshot") }

	oldGeneration, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }
	newGeneration, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }
	if newGeneration <= oldGeneration { t.Fatalf("generation did not advance: %d -> %d", oldGeneration, newGeneration) }

	_, err = InvalidateRemovedTableLineageGraphRevisionNodesForRevision(
		cache, before, after, "ctx", oldGeneration, "late-old-cleanup",
	)
	if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
		t.Fatalf("stale cleanup error = %v, want superseded", err)
	}
	for _, key := range oldKeys {
		if value, ok := cache.Get(key); !ok || value != "old-snapshot" {
			t.Fatalf("stale cleanup deleted prior snapshot key: %v, %v", value, ok)
		}
	}
	if stats := cache.Stats(); stats.Deletes != 0 || stats.Invalidations != 0 {
		t.Fatalf("stale cleanup mutated cache counters: %#v", stats)
	}
}

func TestInvalidateRemovedRevisionNodesCurrentGenerationCleansObsoleteEntries(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	cache := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { cache.Set(key, "old-snapshot") }
	generation, err := cache.BeginRevision("ctx")
	if err != nil { t.Fatal(err) }

	result, err := InvalidateRemovedTableLineageGraphRevisionNodesForRevision(
		cache, before, after, "ctx", generation, "current-revision",
	)
	if err != nil { t.Fatal(err) }
	if result.Requested != 2 || result.Removed != 2 {
		t.Fatalf("cleanup result = %#v, want both obsolete old-root and old-leaf fingerprints removed", result)
	}
}


type newerRevisionStartingAfterPublishCache struct {
	*MemoryTableLineageResultCache
	startedGeneration uint64
}

func (c *newerRevisionStartingAfterPublishCache) SetManyForRevision(executionContext string, generation uint64, entries []TableLineageCacheEntry) error {
	if err := c.MemoryTableLineageResultCache.SetManyForRevision(executionContext, generation, entries); err != nil {
		return err
	}
	next, err := c.MemoryTableLineageResultCache.BeginRevision(executionContext)
	if err != nil {
		return err
	}
	c.startedGeneration = next
	return nil
}

func TestExecuteRevisionWithCacheCleanupDoesNotDeleteAfterNewerRevisionStarts(t *testing.T) {
	before, after := revisionCacheLifecycleGraphs()
	base := NewMemoryTableLineageResultCache()
	oldKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"root", "old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldKeys { base.Set(key, "old-snapshot") }
	cache := &newerRevisionStartingAfterPublishCache{MemoryTableLineageResultCache: base}
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, "ctx", cache)
	if err != nil { t.Fatal(err) }

	_, cleanup, err := ExecuteTableLineageGraphRevisionWithCacheCleanup(
		context.Background(), before, after, plan, "ctx", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			return "new:" + node.ID, nil
		},
		"revision_committed",
	)
	if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
		t.Fatalf("cleanup error = %v, want superseded after newer revision starts", err)
	}
	if cache.startedGeneration == 0 {
		t.Fatal("test cache did not start the competing newer revision")
	}
	if cleanup.Requested != 0 || cleanup.Removed != 0 {
		t.Fatalf("stale cleanup reported mutations: %#v", cleanup)
	}
	oldLeafKeys, err := TableLineageGraphNodeResultCacheKeys(before, []string{"old-leaf"}, "ctx")
	if err != nil { t.Fatal(err) }
	for _, key := range oldLeafKeys {
		if value, ok := cache.Get(key); !ok || value != "old-snapshot" {
			t.Fatalf("older lifecycle deleted old snapshot after newer start: %v, %v", value, ok)
		}
	}
}

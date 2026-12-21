package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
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


func TestRunTableLineageGraphRevisionEvaluatesSharedMultiOutputDependenciesOnce(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{
			{OutputName: "out-a", NodeID: "root-a"},
			{OutputName: "out-b", NodeID: "root-b"},
		},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root-a", PlanNodeID: "project-a", Operation: "Project", Column: "out-a"},
			{ID: "root-b", PlanNodeID: "project-b", Operation: "Project", Column: "out-b"},
			{ID: "shared", PlanNodeID: "shared-transform", Operation: "Transform", Column: "shared"},
			{ID: "leaf", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{
			{From: "root-a", To: "shared", SourceInputIndex: 0},
			{From: "root-b", To: "shared", SourceInputIndex: 0},
			{From: "shared", To: "leaf", SourceInputIndex: 0},
		},
	}
	cache := NewMemoryTableLineageResultCache()
	var counts [4]atomic.Int32
	nodeIndex := map[string]int{"root-a": 0, "root-b": 1, "shared": 2, "leaf": 3}
	result, err := RunTableLineageGraphRevision(
		context.Background(), graph, graph, "multi-output-snapshot", cache, 4,
		func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			counts[nodeIndex[node.ID]].Add(1)
			switch node.ID {
			case "leaf":
				return "leaf-value", nil
			case "shared":
				if inputs["leaf"] != "leaf-value" {
					return nil, errors.New("shared node did not receive its dependency")
				}
				return "shared-value", nil
			case "root-a", "root-b":
				if inputs["shared"] != "shared-value" {
					return nil, errors.New("output root did not receive shared dependency")
				}
				return node.ID + "-value", nil
			default:
				return nil, errors.New("unexpected node")
			}
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	for id, index := range nodeIndex {
		if got := counts[index].Load(); got != 1 {
			t.Fatalf("node %q evaluated %d times; want exactly once", id, got)
		}
	}
	if len(result.Plan.Recompute) != 4 || len(result.Execution.Values) != 4 {
		t.Fatalf("multi-output run did not cover the unique graph nodes: plan=%#v values=%#v", result.Plan, result.Execution.Values)
	}
	if result.Execution.Values["root-a"] != "root-a-value" || result.Execution.Values["root-b"] != "root-b-value" {
		t.Fatalf("output values = %#v", result.Execution.Values)
	}
	if stats := cache.Stats(); stats.Entries != 4 || stats.Writes != 4 {
		t.Fatalf("shared nodes should be published once: %#v", stats)
	}
}

func TestRunTableLineageGraphRevisionRejectsTypedNilCache(t *testing.T) {
	var cache *MemoryTableLineageResultCache
	graph := lineageRevisionRunnerFixture()
	_, err := RunTableLineageGraphRevision(
		context.Background(), graph, graph, "ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			t.Fatal("evaluator must not run with a typed-nil cache")
			return nil, nil
		},
	)
	if err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}


func TestRunTableLineageGraphRevisionPreventsLateOlderPublication(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	cache := NewMemoryTableLineageResultCache()
	oldStarted := make(chan struct{})
	releaseOld := make(chan struct{})
	oldDone := make(chan error, 1)
	go func() {
		_, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "same-context", cache, 1,
			func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
				if node.ID == "leaf" {
					close(oldStarted)
					<-releaseOld
				}
				return "old:" + node.ID, nil
			})
		oldDone <- err
	}()
	select {
	case <-oldStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("older revision did not start")
	}

	newer, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "same-context", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			return "new:" + node.ID, nil
		})
	if err != nil {
		t.Fatalf("newer revision failed to publish: %v", err)
	}
	if newer.Execution.Values["root"] != "new:root" {
		t.Fatalf("newer execution result = %#v", newer.Execution.Values)
	}

	close(releaseOld)
	select {
	case err := <-oldDone:
		if !errors.Is(err, ErrTableLineageRevisionSuperseded) {
			t.Fatalf("older revision error = %v, want superseded", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("older revision did not finish")
	}

	for _, id := range []string{"root", "leaf"} {
		key, err := TableLineageGraphNodeResultCacheKey(graph, id, "same-context")
		if err != nil { t.Fatal(err) }
		value, ok := cache.Get(key)
		if !ok || value != "new:"+id {
			t.Fatalf("cache[%s] = %v, %v; want newer revision value", id, value, ok)
		}
	}
}


type batchOnlyRevisionCache struct {
	base *MemoryTableLineageResultCache
}

func (c *batchOnlyRevisionCache) Get(key string) (any, bool) { return c.base.Get(key) }
func (c *batchOnlyRevisionCache) Set(key string, value any) { c.base.Set(key, value) }
func (c *batchOnlyRevisionCache) Delete(key string) bool { return c.base.Delete(key) }
func (c *batchOnlyRevisionCache) SetMany(entries []TableLineageCacheEntry) error {
	return c.base.SetMany(entries)
}

func (c *batchOnlyRevisionCache) Stats() TableLineageResultCacheStats { return c.base.Stats() }

func TestRunTableLineageGraphRevisionRequiresGenerationFencedCache(t *testing.T) {
	cache := &batchOnlyRevisionCache{base: NewMemoryTableLineageResultCache()}
	called := false
	graph := lineageRevisionRunnerFixture()
	_, err := RunTableLineageGraphRevision(context.Background(), graph, graph, "ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return "value", nil
		})
	if err == nil {
		t.Fatal("expected cache without revision fencing to be rejected")
	}
	if called {
		t.Fatal("evaluator ran without revision publication protection")
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("unsupported cache was mutated: %#v", stats)
	}
}

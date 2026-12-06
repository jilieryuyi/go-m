package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCacheTableLineageGraphExecutionResultPublishesCompleteRevision(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	plan := TableLineageGraphRevisionExecutionPlan{
		ExecutionContext: "snapshot-v1",
		Recompute: []TableLineageNodeExecutionDecision{
			{NodeID: "root", Fingerprint: "root-fp"},
			{NodeID: "leaf", Fingerprint: "leaf-fp"},
		},
	}
	result := TableLineageGraphExecutionResult{Values: map[string]any{"root": "root-value", "leaf": "leaf-value"}}
	if err := CacheTableLineageGraphExecutionResult(cache, plan, result); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ id, fingerprint, want string }{
		{"root", "root-fp", "root-value"},
		{"leaf", "leaf-fp", "leaf-value"},
	} {
		key, err := TableLineageResultCacheKey(item.fingerprint, plan.ExecutionContext)
		if err != nil { t.Fatal(err) }
		if got, ok := cache.Get(key); !ok || got != item.want {
			t.Fatalf("cache[%s] = %v, %v; want %q", item.id, got, ok, item.want)
		}
	}
	if stats := cache.Stats(); stats.Writes != 2 {
		t.Fatalf("cache writes = %d, want 2", stats.Writes)
	}
}

func TestCacheTableLineageGraphExecutionResultValidatesBeforePublishing(t *testing.T) {
	tests := []struct {
		name string
		plan TableLineageGraphRevisionExecutionPlan
		values map[string]any
		want string
	}{
		{
			name: "missing result",
			plan: TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx", Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp"}}},
			values: map[string]any{},
			want: "missing recomputed node",
		},
		{
			name: "missing fingerprint",
			plan: TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx", Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root"}}},
			values: map[string]any{"root": 1},
			want: "fingerprint must not be empty",
		},
		{
			name: "duplicate node",
			plan: TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx", Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp"}, {NodeID: "root", Fingerprint: "fp"}}},
			values: map[string]any{"root": 1},
			want: "duplicate node",
		},
		{
			name: "inconsistent cache key",
			plan: TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx", Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp", CacheKey: "wrong"}}},
			values: map[string]any{"root": 1},
			want: "inconsistent cache key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := NewMemoryTableLineageResultCache()
			err := CacheTableLineageGraphExecutionResult(cache, tt.plan, TableLineageGraphExecutionResult{Values: tt.values})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want substring %q", err, tt.want)
			}
			if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
				t.Fatalf("invalid publication changed cache: %#v", stats)
			}
		})
	}
}

func TestCacheTableLineageGraphExecutionResultChecksReusableCacheIdentity(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	plan := TableLineageGraphRevisionExecutionPlan{
		ExecutionContext: "ctx",
		Reusable: []TableLineageCachedNodeLookup{{AfterNodeID: "leaf", Fingerprint: "fp", CacheKey: "wrong", Hit: true}},
	}
	err := CacheTableLineageGraphExecutionResult(cache, plan, TableLineageGraphExecutionResult{Values: map[string]any{"leaf": "cached"}})
	if err == nil || !strings.Contains(err.Error(), "inconsistent cache key") {
		t.Fatalf("error = %v, want inconsistent cache key", err)
	}
}

type failingBatchLineageCache struct {
	*MemoryTableLineageResultCache
	err error
}

func (c *failingBatchLineageCache) SetMany([]TableLineageCacheEntry) error { return c.err }

func TestCacheTableLineageGraphExecutionResultPropagatesBatchFailure(t *testing.T) {
	wantErr := errors.New("storage unavailable")
	cache := &failingBatchLineageCache{MemoryTableLineageResultCache: NewMemoryTableLineageResultCache(), err: wantErr}
	plan := TableLineageGraphRevisionExecutionPlan{ExecutionContext: "ctx", Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp"}}}
	err := CacheTableLineageGraphExecutionResult(cache, plan, TableLineageGraphExecutionResult{Values: map[string]any{"root": 1}})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped batch error", err)
	}
	if stats := cache.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("failed batch changed cache: %#v", stats)
	}
}


func TestLineageRevisionExecutionCacheRoundTripReusesPublishedValues(t *testing.T) {
	graph := TableLineageGraph{
		Roots: []TableLineageRoot{{OutputName: "out", NodeID: "root"}},
		Nodes: []ColumnLineageGraphNode{
			{ID: "root", PlanNodeID: "project", Operation: "Project", Column: "out"},
			{ID: "leaf", PlanNodeID: "source", Operation: "Source", Column: "value", Terminal: true},
		},
		Edges: []ColumnLineageGraphEdge{{From: "root", To: "leaf", SourceInputIndex: 0}},
	}
	cache := NewMemoryTableLineageResultCache()
	firstPlan, err := BuildTableLineageGraphRevisionExecutionPlan(graph, graph, "snapshot-v1", cache)
	if err != nil { t.Fatal(err) }
	if len(firstPlan.Recompute) != 2 || len(firstPlan.Reusable) != 0 {
		t.Fatalf("initial plan should recompute all nodes: %#v", firstPlan)
	}
	firstResult, err := ExecuteTableLineageGraphRevision(context.Background(), graph, firstPlan, 2,
		func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			if node.ID == "leaf" { return "leaf-value", nil }
			if inputs["leaf"] != "leaf-value" { t.Fatalf("root inputs = %#v", inputs) }
			return "root-value", nil
		})
	if err != nil { t.Fatal(err) }
	if err := CacheTableLineageGraphExecutionResult(cache, firstPlan, firstResult); err != nil { t.Fatal(err) }

	secondPlan, err := BuildTableLineageGraphRevisionExecutionPlan(graph, graph, "snapshot-v1", cache)
	if err != nil { t.Fatal(err) }
	if len(secondPlan.Recompute) != 0 || len(secondPlan.Reusable) != 2 {
		t.Fatalf("second plan should reuse the complete revision: %#v", secondPlan)
	}
	called := false
	secondResult, err := ExecuteTableLineageGraphRevision(context.Background(), graph, secondPlan, 2,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, errors.New("evaluator must not run for fully cached graph")
		})
	if err != nil { t.Fatal(err) }
	if called { t.Fatal("evaluator ran despite complete cache hits") }
	if secondResult.Values["root"] != "root-value" || secondResult.Values["leaf"] != "leaf-value" {
		t.Fatalf("round-trip values = %#v", secondResult.Values)
	}
}


func TestCacheTableLineageGraphExecutionResultRequiresExactResultNodeSet(t *testing.T) {
	cache := NewMemoryTableLineageResultCache()
	key, err := TableLineageResultCacheKey("cached-fp", "ctx")
	if err != nil { t.Fatal(err) }
	plan := TableLineageGraphRevisionExecutionPlan{
		ExecutionContext: "ctx",
		Reusable: []TableLineageCachedNodeLookup{{AfterNodeID: "cached", Fingerprint: "cached-fp", CacheKey: key, Hit: true}},
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "computed", Fingerprint: "computed-fp"}},
	}
	for _, tt := range []struct {
		name string
		values map[string]any
		want string
	}{
		{name: "missing reusable", values: map[string]any{"computed": 1}, want: "missing reusable node"},
		{name: "unexpected node", values: map[string]any{"cached": 2, "computed": 1, "orphan": 3}, want: "unexpected node"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fresh := NewMemoryTableLineageResultCache()
			err := CacheTableLineageGraphExecutionResult(fresh, plan, TableLineageGraphExecutionResult{Values: tt.values})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if stats := fresh.Stats(); stats.Entries != 0 || stats.Writes != 0 {
				t.Fatalf("invalid result changed cache: %#v", stats)
			}
		})
	}
}


func TestCacheTableLineageGraphExecutionResultRejectsTypedNilCache(t *testing.T) {
	var cache *MemoryTableLineageResultCache
	plan := TableLineageGraphRevisionExecutionPlan{
		ExecutionContext: "ctx",
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp"}},
	}
	err := CacheTableLineageGraphExecutionResult(
		cache, plan, TableLineageGraphExecutionResult{Values: map[string]any{"root": 1}},
	)
	if err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
}


// legacyOnlyLineageCache intentionally implements only the original cache
// interface. It cannot promise atomic batch visibility.
type legacyOnlyLineageCache struct {
	inner *MemoryTableLineageResultCache
}

func (c *legacyOnlyLineageCache) Get(key string) (any, bool) { return c.inner.Get(key) }
func (c *legacyOnlyLineageCache) Set(key string, value any) { c.inner.Set(key, value) }
func (c *legacyOnlyLineageCache) Delete(key string) bool { return c.inner.Delete(key) }

func TestCacheTableLineageGraphExecutionResultRequiresAtomicBatchWriter(t *testing.T) {
	inner := NewMemoryTableLineageResultCache()
	cache := &legacyOnlyLineageCache{inner: inner}
	plan := TableLineageGraphRevisionExecutionPlan{
		ExecutionContext: "ctx",
		Recompute: []TableLineageNodeExecutionDecision{{NodeID: "root", Fingerprint: "fp"}},
	}
	err := CacheTableLineageGraphExecutionResult(cache, plan, TableLineageGraphExecutionResult{
		Values: map[string]any{"root": 42},
	})
	if err == nil || !strings.Contains(err.Error(), "does not support atomic batch publication") {
		t.Fatalf("error = %v, want atomic batch writer requirement", err)
	}
	if stats := inner.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("unsupported cache was partially written: %#v", stats)
	}
}

func TestExecuteTableLineageGraphRevisionWithCacheRequiresAtomicBatchWriter(t *testing.T) {
	graph := lineageRevisionRunnerFixture()
	inner := NewMemoryTableLineageResultCache()
	cache := &legacyOnlyLineageCache{inner: inner}
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(graph, graph, "ctx", inner)
	if err != nil {
		t.Fatal(err)
	}
	err = nil
	calls := 0
	_, execErr := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "ctx", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			calls++
			return node.ID, nil
		},
	)
	if execErr == nil || !strings.Contains(execErr.Error(), "does not support atomic batch publication") {
		t.Fatalf("error = %v, want atomic batch writer requirement", execErr)
	}
	if calls != len(graph.Nodes) {
		t.Fatalf("evaluator calls = %d, want %d", calls, len(graph.Nodes))
	}
	if stats := inner.Stats(); stats.Entries != 0 || stats.Writes != 0 {
		t.Fatalf("unsupported cache was partially written: %#v", stats)
	}
}

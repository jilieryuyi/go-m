package runtime

import (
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

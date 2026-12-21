package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestExecuteTableLineageGraphRevisionWithCachePublishesAfterSuccess(t *testing.T) {
	graph, plan := executionEngineFixture()
	cache := NewMemoryTableLineageResultCache()
	result, err := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "snapshot-v1", cache, 2,
		func(_ context.Context, node ColumnLineageGraphNode, inputs map[string]any) (any, error) {
			if node.ID == "shared" && (inputs["left"] != "value:left" || inputs["right"] != "value:right") {
				t.Fatalf("shared inputs = %#v", inputs)
			}
			return "value:" + node.ID, nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Values) != len(graph.Nodes) {
		t.Fatalf("result values = %d, want %d", len(result.Values), len(graph.Nodes))
	}
	index, err := BuildTableLineageGraphReuseIndex(graph)
	if err != nil {
		t.Fatal(err)
	}
	for _, decision := range plan.Recompute {
		key, err := TableLineageResultCacheKey(index.NodeFingerprints[decision.NodeID], "snapshot-v1")
		if err != nil {
			t.Fatal(err)
		}
		value, ok := cache.Get(key)
		if !ok || value != "value:"+decision.NodeID {
			t.Fatalf("cache[%s] = %#v, hit=%v", decision.NodeID, value, ok)
		}
	}
}

func TestExecuteTableLineageGraphRevisionWithCacheDoesNotPublishOnEvaluationFailure(t *testing.T) {
	graph, plan := executionEngineFixture()
	cache := NewMemoryTableLineageResultCache()
	wantErr := errors.New("evaluation failed")
	_, err := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "snapshot-v1", cache, 1,
		func(_ context.Context, node ColumnLineageGraphNode, _ map[string]any) (any, error) {
			if node.ID == "left" {
				return nil, wantErr
			}
			return node.ID, nil
		},
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped evaluation error", err)
	}
	if stats := cache.Stats(); stats.Entries != 0 {
		t.Fatalf("cache entries = %d, want no partial publication", stats.Entries)
	}
}

func TestExecuteTableLineageGraphRevisionWithCacheValidatesBeforeEvaluation(t *testing.T) {
	graph, plan := executionEngineFixture()
	cache := NewMemoryTableLineageResultCache()
	called := false
	_, err := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		},
	)
	if err == nil {
		t.Fatal("expected empty execution context to fail")
	}
	if called {
		t.Fatal("evaluator ran before cache publication inputs were validated")
	}
}

func TestExecuteTableLineageGraphRevisionWithCacheRejectsContextMismatch(t *testing.T) {
	graph, plan := executionEngineFixture()
	plan.ExecutionContext = "snapshot-a"
	called := false
	_, err := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "snapshot-b", NewMemoryTableLineageResultCache(), 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		},
	)
	if err == nil {
		t.Fatal("expected execution-context mismatch")
	}
	if called {
		t.Fatal("evaluator ran with a mismatched execution context")
	}
}


func TestExecuteTableLineageGraphRevisionWithCacheRejectsTypedNilCache(t *testing.T) {
	graph, plan := executionEngineFixture()
	var cache *MemoryTableLineageResultCache
	called := false
	_, err := ExecuteTableLineageGraphRevisionWithCache(
		context.Background(), graph, plan, "ctx", cache, 1,
		func(context.Context, ColumnLineageGraphNode, map[string]any) (any, error) {
			called = true
			return nil, nil
		},
	)
	if err == nil {
		t.Fatal("expected typed-nil cache to be rejected")
	}
	if called {
		t.Fatal("evaluator ran with a typed-nil cache")
	}
}

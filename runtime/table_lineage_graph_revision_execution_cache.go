package runtime

import (
	"context"
	"fmt"
)

// ExecuteTableLineageGraphRevisionWithCache executes a revision and publishes
// recomputed node values to cache only after the complete execution succeeds.
// This prevents failed or cancelled runs from exposing partially computed
// stage values to later revisions. The execution context must include every
// non-lineage input that can affect node evaluation.
func ExecuteTableLineageGraphRevisionWithCache(
	ctx context.Context,
	graph TableLineageGraph,
	plan TableLineageGraphRevisionExecutionPlan,
	executionContext string,
	cache TableLineageResultCache,
	maxConcurrency int,
	evaluate TableLineageNodeEvaluator,
) (TableLineageGraphExecutionResult, error) {
	if isNilTableLineageResultCache(cache) {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("execution context must not be empty")
	}
	if plan.ExecutionContext != "" && plan.ExecutionContext != executionContext {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("execution context %q does not match revision plan context %q", executionContext, plan.ExecutionContext)
	}

	// Resolve every key before execution so invalid graph/node identities fail
	// before evaluators run and no cache writes can be partially applied.
	index, err := BuildTableLineageGraphReuseIndex(graph)
	if err != nil {
		return TableLineageGraphExecutionResult{}, fmt.Errorf("index lineage graph for cache publication: %w", err)
	}
	keys := make(map[string]string, len(plan.Recompute))
	for _, decision := range plan.Recompute {
		if _, exists := keys[decision.NodeID]; exists {
			return TableLineageGraphExecutionResult{}, fmt.Errorf("duplicate recompute node %q", decision.NodeID)
		}
		fingerprint, ok := index.NodeFingerprints[decision.NodeID]
		if !ok {
			return TableLineageGraphExecutionResult{}, fmt.Errorf("unknown recompute node %q", decision.NodeID)
		}
		key, err := TableLineageResultCacheKey(fingerprint, executionContext)
		if err != nil {
			return TableLineageGraphExecutionResult{}, fmt.Errorf("build cache key for recompute node %q: %w", decision.NodeID, err)
		}
		keys[decision.NodeID] = key
	}

	result, err := ExecuteTableLineageGraphRevision(ctx, graph, plan, maxConcurrency, evaluate)
	if err != nil {
		return result, err
	}
	// Validate and assemble the complete publication batch before the first
	// write. Batch-capable caches publish it under one visibility boundary.
	entries := make([]TableLineageCacheEntry, 0, len(plan.Recompute))
	for _, decision := range plan.Recompute {
		value, ok := result.Values[decision.NodeID]
		if !ok {
			return result, fmt.Errorf("successful execution omitted recompute node %q", decision.NodeID)
		}
		entries = append(entries, TableLineageCacheEntry{Key: keys[decision.NodeID], Value: value})
	}
	if batchWriter, ok := cache.(TableLineageResultCacheBatchWriter); ok {
		if err := batchWriter.SetMany(entries); err != nil {
			return result, fmt.Errorf("publish lineage result cache batch: %w", err)
		}
		return result, nil
	}
	// Generic cache implementations retain compatibility through the base
	// interface. All entries have already been validated before this fallback.
	for _, entry := range entries {
		cache.Set(entry.Key, entry.Value)
	}
	return result, nil
}

package runtime

import (
	"context"
	"fmt"
)

// ExecuteTableLineageGraphRevisionWithCacheCleanup executes and publishes a
// generation-fenced revision before evicting cache entries that are no longer
// reachable. Both publication and cleanup are fenced by the same generation;
// a newer run starting between those phases prevents stale cleanup.
func ExecuteTableLineageGraphRevisionWithCacheCleanup(
	ctx context.Context,
	before TableLineageGraph,
	after TableLineageGraph,
	plan TableLineageGraphRevisionExecutionPlan,
	executionContext string,
	cache TableLineageResultCache,
	maxConcurrency int,
	evaluate TableLineageNodeEvaluator,
	reason string,
) (TableLineageGraphExecutionResult, TableLineageCacheInvalidation, error) {
	if isNilTableLineageResultCache(cache) {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("lineage result cache must not be nil")
	}
	if ctx == nil {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("execution context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, err
	}
	if executionContext == "" {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("execution context must not be empty")
	}
	revisionWriter, ok := cache.(TableLineageResultCacheRevisionWriter)
	if !ok {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("lineage result cache does not support revision generation fencing")
	}
	if plan.ExecutionContext != "" && plan.ExecutionContext != executionContext {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("execution context %q does not match revision plan context %q", executionContext, plan.ExecutionContext)
	}
	// Validate both snapshots before any evaluator or cache mutation. This makes
	// cleanup deterministic after successful publication.
	if _, err := BuildTableLineageGraphReuseIndex(before); err != nil {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("validate before snapshot: %w", err)
	}
	if _, err := BuildTableLineageGraphReuseIndex(after); err != nil {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("validate after snapshot: %w", err)
	}

	generation, err := revisionWriter.BeginRevision(executionContext)
	if err != nil {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("begin lineage revision generation: %w", err)
	}
	result, err := ExecuteTableLineageGraphRevision(ctx, after, plan, maxConcurrency, evaluate)
	if err != nil {
		return result, TableLineageCacheInvalidation{}, err
	}
	if err := ctx.Err(); err != nil {
		return result, TableLineageCacheInvalidation{}, err
	}
	if err := CacheTableLineageGraphExecutionResultForRevision(cache, plan, result, generation); err != nil {
		return result, TableLineageCacheInvalidation{}, fmt.Errorf("publish lineage graph revision results: %w", err)
	}
	// Cleanup is fenced by the same generation as publication. If a newer
	// revision starts after publication but before cleanup, it prevents this
	// older lifecycle from deleting entries needed by the newer snapshot.
	cleanup, err := InvalidateRemovedTableLineageGraphRevisionNodesForRevision(
		cache, before, after, executionContext, generation, reason,
	)
	if err != nil {
		return result, TableLineageCacheInvalidation{}, fmt.Errorf("clean obsolete revision cache after successful publication: %w", err)
	}
	return result, cleanup, nil
}

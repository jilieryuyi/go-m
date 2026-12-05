package runtime

import (
	"context"
	"fmt"
)

// ExecuteTableLineageGraphRevisionWithCacheCleanup executes and publishes a
// final revision before evicting cache entries that are no longer reachable.
// The before snapshot remains fully cached if evaluation or publication fails.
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
	if executionContext == "" {
		return TableLineageGraphExecutionResult{}, TableLineageCacheInvalidation{}, fmt.Errorf("execution context must not be empty")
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

	result, err := ExecuteTableLineageGraphRevisionWithCache(
		ctx, after, plan, executionContext, cache, maxConcurrency, evaluate,
	)
	if err != nil {
		return result, TableLineageCacheInvalidation{}, err
	}
	// Publication has completed successfully. Only now may obsolete entries
	// be removed; failed or cancelled executions leave the old snapshot intact.
	cleanup, err := InvalidateRemovedTableLineageGraphRevisionNodes(
		cache, before, after, executionContext, reason,
	)
	if err != nil {
		return result, TableLineageCacheInvalidation{}, fmt.Errorf("clean obsolete revision cache after successful publication: %w", err)
	}
	return result, cleanup, nil
}

package runtime

import (
	"context"
	"fmt"
)

// TableLineageGraphRevisionRunResult is the complete outcome of one
// cache-aware revision run. The plan is retained for diagnostics and the
// execution result contains both reused and newly computed node values.
type TableLineageGraphRevisionRunResult struct {
	Plan      TableLineageGraphRevisionExecutionPlan
	Execution TableLineageGraphExecutionResult
}

// RunTableLineageGraphRevision performs the complete incremental execution
// lifecycle: build a cache-aware plan, execute its recompute nodes, and publish
// successful results back to the cache. Cache publication is skipped whenever
// planning or evaluation fails.
func RunTableLineageGraphRevision(
	ctx context.Context,
	before TableLineageGraph,
	after TableLineageGraph,
	executionContext string,
	cache TableLineageResultCache,
	maxConcurrency int,
	evaluate TableLineageNodeEvaluator,
) (TableLineageGraphRevisionRunResult, error) {
	if isNilTableLineageResultCache(cache) {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("lineage result cache must not be nil")
	}
	if ctx == nil {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("execution context must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return TableLineageGraphRevisionRunResult{}, err
	}
	if executionContext == "" {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("execution context must not be empty")
	}
	// A revision run must have something to execute: an empty final snapshot
	// carries no outputs, so planning it would silently succeed with no work.
	if len(after.Roots) == 0 || len(after.Nodes) == 0 {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("lineage revision run requires a non-empty final graph")
	}
	revisionWriter, ok := cache.(TableLineageResultCacheRevisionWriter)
	if !ok {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("lineage result cache does not support revision generation fencing")
	}
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, executionContext, cache)
	if err != nil {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("build lineage revision execution plan: %w", err)
	}
	generation, err := revisionWriter.BeginRevision(executionContext)
	if err != nil {
		return TableLineageGraphRevisionRunResult{Plan: plan}, fmt.Errorf("begin lineage revision generation: %w", err)
	}
	execution, err := ExecuteTableLineageGraphRevision(ctx, after, plan, maxConcurrency, evaluate)
	if err != nil {
		return TableLineageGraphRevisionRunResult{
			Plan: plan, Execution: execution,
		}, fmt.Errorf("execute lineage graph revision: %w", err)
	}
	if err := CacheTableLineageGraphExecutionResultForRevision(cache, plan, execution, generation); err != nil {
		return TableLineageGraphRevisionRunResult{
			Plan: plan, Execution: execution,
		}, fmt.Errorf("publish lineage graph revision results: %w", err)
	}
	return TableLineageGraphRevisionRunResult{Plan: plan, Execution: execution}, nil
}

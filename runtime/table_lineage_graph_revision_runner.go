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
	plan, err := BuildTableLineageGraphRevisionExecutionPlan(before, after, executionContext, cache)
	if err != nil {
		return TableLineageGraphRevisionRunResult{}, fmt.Errorf("build lineage revision execution plan: %w", err)
	}
	execution, err := ExecuteTableLineageGraphRevision(ctx, after, plan, maxConcurrency, evaluate)
	if err != nil {
		return TableLineageGraphRevisionRunResult{
			Plan: plan, Execution: execution,
		}, fmt.Errorf("execute lineage graph revision: %w", err)
	}
	if err := CacheTableLineageGraphExecutionResult(cache, plan, execution); err != nil {
		return TableLineageGraphRevisionRunResult{
			Plan: plan, Execution: execution,
		}, fmt.Errorf("publish lineage graph revision results: %w", err)
	}
	return TableLineageGraphRevisionRunResult{Plan: plan, Execution: execution}, nil
}

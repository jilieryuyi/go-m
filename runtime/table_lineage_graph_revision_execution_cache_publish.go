package runtime

import (
	"fmt"
	"sort"
)

// CacheTableLineageGraphExecutionResult publishes recomputed values only after
// an execution has completed successfully. Reusable values are already cached
// and are not written again. A batch-capable cache receives the complete set
// through SetMany so readers cannot observe a partially published revision.
func CacheTableLineageGraphExecutionResult(cache TableLineageResultCache, plan TableLineageGraphRevisionExecutionPlan, result TableLineageGraphExecutionResult) error {
	return cacheTableLineageGraphExecutionResult(cache, plan, result, 0)
}

// CacheTableLineageGraphExecutionResultForRevision publishes only when the
// supplied generation is still current for the plan's execution context.
func CacheTableLineageGraphExecutionResultForRevision(cache TableLineageResultCache, plan TableLineageGraphRevisionExecutionPlan, result TableLineageGraphExecutionResult, generation uint64) error {
	if generation == 0 {
		return fmt.Errorf("revision generation must not be zero")
	}
	if _, ok := cache.(TableLineageResultCacheRevisionWriter); !ok {
		return fmt.Errorf("lineage result cache does not support revision generation fencing")
	}
	return cacheTableLineageGraphExecutionResult(cache, plan, result, generation)
}

func cacheTableLineageGraphExecutionResult(cache TableLineageResultCache, plan TableLineageGraphRevisionExecutionPlan, result TableLineageGraphExecutionResult, generation uint64) error {
	if isNilTableLineageResultCache(cache) {
		return fmt.Errorf("lineage result cache must not be nil")
	}
	if plan.ExecutionContext == "" {
		return fmt.Errorf("execution plan context must not be empty")
	}

	entries := make([]TableLineageCacheEntry, 0, len(plan.Recompute))
	seen := make(map[string]struct{}, len(plan.Recompute)+len(plan.Reusable))
	for _, reusable := range plan.Reusable {
		if reusable.AfterNodeID == "" {
			return fmt.Errorf("execution plan contains an empty reusable node ID")
		}
		if _, duplicate := seen[reusable.AfterNodeID]; duplicate {
			return fmt.Errorf("execution plan contains duplicate node %q", reusable.AfterNodeID)
		}
		seen[reusable.AfterNodeID] = struct{}{}
		if !reusable.Hit {
			return fmt.Errorf("reusable node %q has no cache hit", reusable.AfterNodeID)
		}
		key, err := TableLineageResultCacheKey(reusable.Fingerprint, plan.ExecutionContext)
		if err != nil {
			return fmt.Errorf("build reusable cache key for node %q: %w", reusable.AfterNodeID, err)
		}
		if reusable.CacheKey != key {
			return fmt.Errorf("reusable node %q has an inconsistent cache key", reusable.AfterNodeID)
		}
		if _, ok := result.Values[reusable.AfterNodeID]; !ok {
			return fmt.Errorf("execution result is missing reusable node %q", reusable.AfterNodeID)
		}
	}

	decisions := append([]TableLineageNodeExecutionDecision(nil), plan.Recompute...)
	sort.Slice(decisions, func(i, j int) bool { return decisions[i].NodeID < decisions[j].NodeID })
	for _, decision := range decisions {
		if decision.NodeID == "" {
			return fmt.Errorf("execution plan contains an empty recompute node ID")
		}
		if _, duplicate := seen[decision.NodeID]; duplicate {
			return fmt.Errorf("execution plan contains duplicate node %q", decision.NodeID)
		}
		seen[decision.NodeID] = struct{}{}
		value, ok := result.Values[decision.NodeID]
		if !ok {
			return fmt.Errorf("execution result is missing recomputed node %q", decision.NodeID)
		}
		key, err := TableLineageResultCacheKey(decision.Fingerprint, plan.ExecutionContext)
		if err != nil {
			return fmt.Errorf("build recompute cache key for node %q: %w", decision.NodeID, err)
		}
		if decision.CacheKey != "" && decision.CacheKey != key {
			return fmt.Errorf("recompute node %q has an inconsistent cache key", decision.NodeID)
		}
		entries = append(entries, TableLineageCacheEntry{Key: key, Value: value})
	}
	for id := range result.Values {
		if _, expected := seen[id]; !expected {
			return fmt.Errorf("execution result contains unexpected node %q", id)
		}
	}

	if generation != 0 {
		writer := cache.(TableLineageResultCacheRevisionWriter)
		if err := writer.SetManyForRevision(plan.ExecutionContext, generation, entries); err != nil {
			return fmt.Errorf("publish lineage result cache batch for generation %d: %w", generation, err)
		}
	} else if err := publishTableLineageCacheBatch(cache, entries); err != nil {
		return fmt.Errorf("publish lineage result cache batch: %w", err)
	}
	return nil
}

// publishTableLineageCacheBatch requires an all-or-nothing writer. The base
// Get/Set/Delete interface cannot express rollback or atomic visibility, so
// silently falling back to individual Set calls would violate revision
// publication guarantees.
func publishTableLineageCacheBatch(cache TableLineageResultCache, entries []TableLineageCacheEntry) error {
	batch, ok := cache.(TableLineageResultCacheBatchWriter)
	if !ok {
		return fmt.Errorf("lineage result cache does not support atomic batch publication")
	}
	return batch.SetMany(entries)
}

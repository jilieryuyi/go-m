package runtime

import (
	"fmt"
	"sort"
)

// TableLineageNodeExecutionDecision is a final-snapshot node that must be
// recomputed because it is new, has no semantic predecessor, or missed cache.
type TableLineageNodeExecutionDecision struct {
	NodeID string `json:"nodeId"`
	Fingerprint string `json:"fingerprint"`
	CacheKey string `json:"cacheKey,omitempty"`
	Reason string `json:"reason"`
}

// TableLineageGraphRevisionExecutionPlan combines semantic revision matching
// and cache lookup into one conservative node-level execution plan.
type TableLineageGraphRevisionExecutionPlan struct {
	ExecutionContext string `json:"executionContext"`
	Reusable []TableLineageCachedNodeLookup `json:"reusable,omitempty"`
	Recompute []TableLineageNodeExecutionDecision `json:"recompute,omitempty"`
	RemovedNodeIDs []string `json:"removedNodeIds,omitempty"`
}

// TableLineageGraphRevisionExecutionPlan builds an execution plan for the
// final graph. A node is reusable only when it has a semantic predecessor and
// its result is present in the exact execution context. All other final nodes
// are conservatively scheduled for recomputation.
func BuildTableLineageGraphRevisionExecutionPlan(before, after TableLineageGraph, executionContext string, cache TableLineageResultCache) (TableLineageGraphRevisionExecutionPlan, error) {
	return BuildTableLineageGraphRevisionExecutionPlanWithInvalidation(before, after, executionContext, cache, nil)
}

// BuildTableLineageGraphRevisionExecutionPlanWithInvalidation overlays explicit
// lineage invalidation decisions on semantic matching and cache lookup. An
// invalidated final-snapshot node is always recomputed, even if its semantic
// predecessor has a cache hit in the current execution context. The invalidated
// IDs must refer to nodes in the final graph; this catches stale impact results.
func BuildTableLineageGraphRevisionExecutionPlanWithInvalidation(before, after TableLineageGraph, executionContext string, cache TableLineageResultCache, invalidatedNodeIDs []string) (TableLineageGraphRevisionExecutionPlan, error) {
	if executionContext == "" { return TableLineageGraphRevisionExecutionPlan{}, fmt.Errorf("execution context must not be empty") }
	if isNilTableLineageResultCache(cache) { return TableLineageGraphRevisionExecutionPlan{}, fmt.Errorf("lineage result cache must not be nil") }
	beforeIndex, err := BuildTableLineageGraphReuseIndex(before)
	if err != nil { return TableLineageGraphRevisionExecutionPlan{}, fmt.Errorf("index before graph: %w", err) }
	afterIndex, err := BuildTableLineageGraphReuseIndex(after)
	if err != nil { return TableLineageGraphRevisionExecutionPlan{}, fmt.Errorf("index after graph: %w", err) }
	lookups, err := TableLineageGraphRevisionCacheLookups(before, after, executionContext, cache)
	if err != nil { return TableLineageGraphRevisionExecutionPlan{}, err }

	lookupByAfterID := make(map[string]TableLineageCachedNodeLookup, len(lookups))
	matchedBefore := make(map[string]struct{}, len(lookups))
	invalidated := make(map[string]struct{}, len(invalidatedNodeIDs))
	for _, id := range invalidatedNodeIDs {
		if _, exists := afterIndex.NodeFingerprints[id]; !exists {
			return TableLineageGraphRevisionExecutionPlan{}, fmt.Errorf("invalidated node %q is absent from final graph", id)
		}
		if _, duplicate := invalidated[id]; duplicate { continue }
		invalidated[id] = struct{}{}
	}
	afterNodeIDs := make(map[string]struct{}, len(afterIndex.NodeFingerprints))
	for id := range afterIndex.NodeFingerprints { afterNodeIDs[id] = struct{}{} }
	for _, lookup := range lookups {
		lookupByAfterID[lookup.AfterNodeID] = lookup
		matchedBefore[lookup.BeforeNodeID] = struct{}{}
	}
	plan := TableLineageGraphRevisionExecutionPlan{ExecutionContext: executionContext}
	afterIDs := make([]string, 0, len(afterIndex.NodeFingerprints))
	for id := range afterIndex.NodeFingerprints { afterIDs = append(afterIDs, id) }
	sort.Strings(afterIDs)
	for _, id := range afterIDs {
		fingerprint := afterIndex.NodeFingerprints[id]
		if _, forceRecompute := invalidated[id]; forceRecompute {
			decision := TableLineageNodeExecutionDecision{NodeID:id, Fingerprint:fingerprint, Reason:"invalidated"}
			if lookup, ok := lookupByAfterID[id]; ok { decision.CacheKey = lookup.CacheKey }
			plan.Recompute = append(plan.Recompute, decision)
			continue
		}
		if lookup, ok := lookupByAfterID[id]; ok {
			if lookup.Hit {
				plan.Reusable = append(plan.Reusable, lookup)
				continue
			}
			plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{
				NodeID:id, Fingerprint:fingerprint, CacheKey:lookup.CacheKey, Reason:"cache_miss",
			})
			continue
		}
		plan.Recompute = append(plan.Recompute, TableLineageNodeExecutionDecision{
			NodeID:id, Fingerprint:fingerprint, Reason:"new_or_changed_node",
		})
	}
	for id := range beforeIndex.NodeFingerprints {
		if _, stillPresent := afterNodeIDs[id]; stillPresent { continue }
		if _, ok := matchedBefore[id]; !ok { plan.RemovedNodeIDs = append(plan.RemovedNodeIDs, id) }
	}
	sort.Slice(plan.Reusable, func(i,j int) bool { return plan.Reusable[i].AfterNodeID < plan.Reusable[j].AfterNodeID })
	sort.Slice(plan.Recompute, func(i,j int) bool { return plan.Recompute[i].NodeID < plan.Recompute[j].NodeID })
	sort.Strings(plan.RemovedNodeIDs)
	return plan,nil
}


// BuildTableLineageGraphRevisionExecutionPlanFromImpact connects endpoint
// lineage analysis directly to cache-aware execution planning. The impact's
// extracted Before and After subgraphs are the sole graph inputs, preventing
// callers from accidentally combining invalidation IDs from one revision pair
// with execution graphs from another pair.
func BuildTableLineageGraphRevisionExecutionPlanFromImpact(impact TableLineageGraphRevisionImpact, executionContext string, cache TableLineageResultCache) (TableLineageGraphRevisionExecutionPlan, TableLineageIncrementalImpact, error) {
	incremental, err := TableLineageGraphRevisionIncrementalImpact(impact)
	if err != nil {
		return TableLineageGraphRevisionExecutionPlan{}, TableLineageIncrementalImpact{}, fmt.Errorf("derive incremental lineage impact: %w", err)
	}
	plan, err := BuildTableLineageGraphRevisionExecutionPlanWithInvalidation(
		impact.Before, impact.After, executionContext, cache, incremental.RecomputeNodeIDs,
	)
	if err != nil {
		return TableLineageGraphRevisionExecutionPlan{}, incremental, fmt.Errorf("build execution plan from revision impact: %w", err)
	}
	return plan, incremental, nil
}

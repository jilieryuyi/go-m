package runtime

import (
	"fmt"
	"sort"
)

// InvalidateRemovedTableLineageGraphRevisionNodes removes cached values for
// semantic nodes that disappeared between two snapshots. A fingerprint that
// is still present anywhere in the final graph is retained, even if its
// concrete node ID changed or an output was removed. This protects shared
// dependencies and regenerated identities from premature cache deletion.
func InvalidateRemovedTableLineageGraphRevisionNodes(cache TableLineageResultCache, before, after TableLineageGraph, executionContext, reason string) (TableLineageCacheInvalidation, error) {
	if cache == nil {
		return TableLineageCacheInvalidation{}, fmt.Errorf("lineage result cache must not be nil")
	}
	if executionContext == "" {
		return TableLineageCacheInvalidation{}, fmt.Errorf("execution context must not be empty")
	}
	beforeIndex, err := BuildTableLineageGraphReuseIndex(before)
	if err != nil {
		return TableLineageCacheInvalidation{}, fmt.Errorf("index before graph: %w", err)
	}
	afterIndex, err := BuildTableLineageGraphReuseIndex(after)
	if err != nil {
		return TableLineageCacheInvalidation{}, fmt.Errorf("index after graph: %w", err)
	}

	finalFingerprints := make(map[string]struct{}, len(afterIndex.NodeFingerprints))
	for _, fingerprint := range afterIndex.NodeFingerprints {
		finalFingerprints[fingerprint] = struct{}{}
	}
	removedIDs := make([]string, 0)
	for id := range beforeIndex.NodeFingerprints {
		if _, sameID := afterIndex.NodeFingerprints[id]; sameID {
			continue
		}
		removedIDs = append(removedIDs, id)
	}
	sort.Strings(removedIDs)

	keys := make([]string, 0, len(removedIDs))
	seenKeys := make(map[string]struct{}, len(removedIDs))
	for _, id := range removedIDs {
		fingerprint := beforeIndex.NodeFingerprints[id]
		if _, stillUsed := finalFingerprints[fingerprint]; stillUsed {
			continue
		}
		key, err := TableLineageResultCacheKey(fingerprint, executionContext)
		if err != nil {
			return TableLineageCacheInvalidation{}, fmt.Errorf("build cache key for removed node %q: %w", id, err)
		}
		if _, duplicate := seenKeys[key]; duplicate {
			continue
		}
		seenKeys[key] = struct{}{}
		keys = append(keys, key)
	}
	result := TableLineageCacheInvalidation{Reason: reason, Requested: len(keys)}
	if batch, ok := cache.(interface {
		DeleteMany([]string, string) TableLineageCacheInvalidation
	}); ok {
		return batch.DeleteMany(keys, reason), nil
	}
	for _, key := range keys {
		if cache.Delete(key) {
			result.Removed++
		}
	}
	return result, nil
}

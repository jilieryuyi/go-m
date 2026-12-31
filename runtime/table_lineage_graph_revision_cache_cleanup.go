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
	return invalidateRemovedTableLineageGraphRevisionNodes(cache, before, after, executionContext, reason, 0)
}

// InvalidateRemovedTableLineageGraphRevisionNodesForRevision deletes obsolete
// entries only if generation is still current. A newer run fences this cleanup
// exactly as it fences stale publication.
func InvalidateRemovedTableLineageGraphRevisionNodesForRevision(cache TableLineageResultCache, before, after TableLineageGraph, executionContext string, generation uint64, reason string) (TableLineageCacheInvalidation, error) {
	if generation == 0 {
		return TableLineageCacheInvalidation{}, fmt.Errorf("revision generation must not be zero")
	}
	if _, ok := cache.(TableLineageResultCacheRevisionWriter); !ok {
		return TableLineageCacheInvalidation{}, fmt.Errorf("lineage result cache does not support revision generation fencing")
	}
	return invalidateRemovedTableLineageGraphRevisionNodes(cache, before, after, executionContext, reason, generation)
}

func invalidateRemovedTableLineageGraphRevisionNodes(cache TableLineageResultCache, before, after TableLineageGraph, executionContext, reason string, generation uint64) (TableLineageCacheInvalidation, error) {
	if isNilTableLineageResultCache(cache) {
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
	candidateIDs := make([]string, 0)
	for id := range beforeIndex.NodeFingerprints {
		candidateIDs = append(candidateIDs, id)
	}
	sort.Strings(candidateIDs)

	keys := make([]string, 0, len(candidateIDs))
	seenKeys := make(map[string]struct{}, len(candidateIDs))
	for _, id := range candidateIDs {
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
	if generation != 0 {
		writer := cache.(TableLineageResultCacheRevisionWriter)
		return writer.DeleteManyForRevision(executionContext, generation, keys, reason)
	}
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

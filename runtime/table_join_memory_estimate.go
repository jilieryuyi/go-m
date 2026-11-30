package runtime

import (
	"fmt"
)

// JoinBuildMemoryEstimate is a deterministic, architecture-independent estimate
// of the retained state for the current right/build-side streaming join plan.
// It is a planning aid, not an exact Go heap measurement. In particular, it
// excludes the payloads already owned by source Values, allocator size classes,
// map growth slack, and temporary allocations.
type JoinBuildMemoryEstimate struct {
	BuildRows             int
	MaterializedRowRefs   int64
	RightMatchTracking    int64
	HashIndexBase         int64
	HashKeyStorage        int64
	HashBucketEntries     int64
	Hashable              bool
	CompositeFallbackAt   int // -1 when every build key is hashable
}

// TotalBytes returns the sum of the deterministic estimate components.
func (e JoinBuildMemoryEstimate) TotalBytes() int64 {
	return e.MaterializedRowRefs + e.RightMatchTracking + e.HashIndexBase +
		e.HashKeyStorage + e.HashBucketEntries
}

// EstimateJoinBuildMemory estimates the build-side state for JoinLazy without
// consuming a lazy table. The right table must already be materialized because
// its row count and key values are required. The estimate mirrors the current
// streaming join's accounting constants and stops hash-index estimates at the
// first composite key, where execution switches to semantic scan fallback.
func EstimateJoinBuildMemory(right *Table, rightKeys []string, kind JoinKind) (JoinBuildMemoryEstimate, error) {
	var estimate JoinBuildMemoryEstimate
	if right == nil {
		return estimate, fmt.Errorf("EstimateJoinBuildMemory requires a build table")
	}
	if len(rightKeys) == 0 {
		return estimate, fmt.Errorf("EstimateJoinBuildMemory requires at least one key column")
	}
	if kind < JoinKindInner || kind > JoinKindRightAnti {
		return estimate, fmt.Errorf("unsupported join kind %d", kind)
	}
	if right.iteratorFactory != nil {
		return estimate, fmt.Errorf("EstimateJoinBuildMemory requires a materialized build table")
	}
	for _, name := range rightKeys {
		if tableColumnIndex(right.columns, name) < 0 {
			return estimate, fmt.Errorf("unknown right join key column %q", name)
		}
	}

	estimate.BuildRows = len(right.rows)
	estimate.MaterializedRowRefs = int64(len(right.rows)) * 24
	estimate.HashIndexBase = 64
	estimate.Hashable = true
	estimate.CompositeFallbackAt = -1
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti {
		estimate.RightMatchTracking = int64(len(right.rows)) + 64
	}

	context := NewEvaluationContext()
	estimateKeys := make([]string, 0)
	for index, row := range right.rows {
		key, ok, err := tableRowKey(row, rightKeys, context)
		if err != nil {
			return JoinBuildMemoryEstimate{}, fmt.Errorf("build row %d: %w", index, err)
		}
		if !ok {
			estimate.Hashable = false
			estimate.CompositeFallbackAt = index
			break
		}
		// The production join charges a key once per distinct bucket and one
		// eight-byte row index for every build row.
		if _, exists := seenJoinEstimateKey(estimateKeys, key); !exists {
			estimate.HashKeyStorage += int64(len(key) + 88)
			estimateKeys = append(estimateKeys, key)
		}
		estimate.HashBucketEntries += 8
	}
	return estimate, nil
}


func seenJoinEstimateKey(keys []string, key string) (int, bool) {
	for i, existing := range keys {
		if existing == key {
			return i, true
		}
	}
	return 0, false
}

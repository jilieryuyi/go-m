package runtime

import (
	"errors"
	"fmt"
)

var (
	// ErrJoinBuildMemoryBudget indicates that the estimated retained join state
	// exceeds the caller-supplied byte budget.
	ErrJoinBuildMemoryBudget = errors.New("join build memory budget exceeded")
	// ErrInvalidJoinBuildMemoryBudget indicates a negative caller-supplied budget.
	ErrInvalidJoinBuildMemoryBudget = errors.New("join build memory budget must not be negative")
)

// JoinBuildMemoryEstimate is a deterministic, architecture-independent estimate
// of the retained state for the current right/build-side streaming join plan.
// It is a planning aid, not an exact Go heap measurement. In particular, it
// excludes the payloads already owned by source Values, allocator size classes,
// Go map bucket growth slack, and temporary allocations. Controlled per-key index-slice slack is included.
type JoinBuildMemoryEstimate struct {
	BuildRows           int
	MaterializedRowRefs int64
	RightMatchTracking  int64
	HashIndexBase       int64
	HashKeyStorage      int64
	HashBucketEntries   int64
	HashBucketCapacitySlack int64
	CompositeFallbackRows int64
	CompositeFallbackCapacitySlack int64
	Hashable            bool
	CompositeFallbackAt int // -1 when every build key is hashable
}

// TotalBytes returns the sum of all estimate components, including row
// references for callers comparing the full retained-state estimate.
func (e JoinBuildMemoryEstimate) TotalBytes() int64 {
	return e.MaterializedRowRefs + e.BudgetBytes()
}

// BudgetBytes returns only the components currently charged by the streaming
// join to EvaluationContext's shared byte budget. MaterializedRowRefs describes
// retained references in the build snapshot but is not currently charged by
// JoinLazy; callers must not subtract it from an execution budget.
func (e JoinBuildMemoryEstimate) BudgetBytes() int64 {
	return e.RightMatchTracking + e.HashIndexBase + e.HashKeyStorage + e.HashBucketEntries + e.HashBucketCapacitySlack + e.CompositeFallbackRows + e.CompositeFallbackCapacitySlack
}

// FitsBudget reports whether the currently budget-accounted estimate fits
// within availableBytes. A negative budget is always rejected.
func (e JoinBuildMemoryEstimate) FitsBudget(availableBytes int64) bool {
	return availableBytes >= 0 && e.BudgetBytes() <= availableBytes
}

// CheckBudget performs a preflight check against an explicitly supplied
// remaining byte budget. It does not reserve or consume bytes in an
// EvaluationContext, and it does not account for materializing a lazy source.
func (e JoinBuildMemoryEstimate) CheckBudget(availableBytes int64) error {
	if availableBytes < 0 {
		return ErrInvalidJoinBuildMemoryBudget
	}
	needed := e.BudgetBytes()
	if needed > availableBytes {
		return fmt.Errorf("%w: need %d bytes, have %d", ErrJoinBuildMemoryBudget, needed, availableBytes)
	}
	return nil
}

// EstimateJoinBuildMemory estimates the build-side state for JoinLazy without
// consuming a lazy table. The right table must already be materialized because
// its row count and key values are required. The estimate mirrors the current
// streaming join's accounting constants: hashable keys share the hash index,
// while composite keys use a separate list of row indexes.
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
	estimate.HashIndexBase = tableHashIndexBaseBytes
	estimate.Hashable = true
	estimate.CompositeFallbackAt = -1
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti {
		trackingBytes, sizeErr := tableJoinMatchTrackingBytes(len(right.rows))
		if sizeErr != nil { return JoinBuildMemoryEstimate{}, sizeErr }
		estimate.RightMatchTracking = trackingBytes
	}

	context := NewEvaluationContext()
	estimateKeys := make(map[string]struct{})
	bucketLengths := make(map[string]int)
	bucketCapacities := make(map[string]int)
	fallbackLength := 0
	fallbackCapacity := 0
	for index, row := range right.rows {
		key, ok, err := tableRowKey(row, rightKeys, context)
		if err != nil {
			return JoinBuildMemoryEstimate{}, fmt.Errorf("build row %d: %w", index, err)
		}
		if !ok {
			if estimate.CompositeFallbackAt < 0 { estimate.CompositeFallbackAt = index }
			estimate.CompositeFallbackRows += tableHashIndexRowSlotBytes
			if fallbackLength == fallbackCapacity {
				nextCapacity, slack := tableSliceGrowthSlack(fallbackCapacity, fallbackLength+1, tableHashIndexRowSlotBytes)
				estimate.CompositeFallbackCapacitySlack += slack
				fallbackCapacity = nextCapacity
			}
			fallbackLength++
			continue
		}
		// The production join charges a key once per distinct bucket and one
		// eight-byte row index for every hashable build row.
		if _, exists := estimateKeys[key]; !exists {
			estimate.HashKeyStorage += tableHashIndexKeyEntryBytes(key)
			estimateKeys[key] = struct{}{}
		}
		estimate.HashBucketEntries += tableHashIndexRowSlotBytes
		bucketLength := bucketLengths[key]
		bucketCapacity := bucketCapacities[key]
		if bucketLength == bucketCapacity {
			nextCapacity, slack := tableSliceGrowthSlack(bucketCapacity, bucketLength+1, tableHashIndexRowSlotBytes)
			estimate.HashBucketCapacitySlack += slack
			bucketCapacities[key] = nextCapacity
		}
		bucketLengths[key] = bucketLength + 1
	}
	estimate.Hashable = estimate.CompositeFallbackAt < 0
	return estimate, nil
}

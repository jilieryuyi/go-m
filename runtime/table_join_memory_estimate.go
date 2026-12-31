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
	// HashDistinctKeys counts unique hashable build keys. It exposes index
	// cardinality separately from BuildRows and bucket-entry volume.
	HashDistinctKeys    int
	// HashDuplicateRows counts hashable build rows beyond the first row per key.
	HashDuplicateRows int
	// MaxHashBucketRows is the largest row-index slice for any one hash key.
	MaxHashBucketRows int
	HashBucketEntries   int64
	HashBucketCapacitySlack int64
	CompositeFallbackRows int64
	CompositeFallbackCapacitySlack int64
	Hashable            bool
	CompositeFallbackAt int // -1 when every build key is hashable
}

// checkedJoinEstimateAdd adds non-negative estimate components without overflow.
func checkedJoinEstimateAdd(current, delta int64) (int64, error) {
	if current < 0 || delta < 0 { return 0, fmt.Errorf("negative join memory estimate component: current=%d delta=%d", current, delta) }
	const maxInt64 = int64(^uint64(0) >> 1)
	if delta > maxInt64-current { return 0, fmt.Errorf("join memory estimate overflow: %d + %d", current, delta) }
	return current + delta, nil
}

func (e JoinBuildMemoryEstimate) budgetBytesChecked() (int64, bool) {
	components := [...]int64{e.RightMatchTracking, e.HashIndexBase, e.HashKeyStorage, e.HashBucketEntries, e.HashBucketCapacitySlack, e.CompositeFallbackRows, e.CompositeFallbackCapacitySlack}
	var total int64
	for _, component := range components { if component < 0 || component > int64(^uint64(0)>>1)-total { return int64(^uint64(0)>>1), false }; total += component }
	return total, true
}

// TotalBytes returns the sum of all estimate components, saturating on overflow.
func (e JoinBuildMemoryEstimate) TotalBytes() int64 {
	budget, ok := e.budgetBytesChecked()
	if !ok || e.MaterializedRowRefs < 0 || e.MaterializedRowRefs > int64(^uint64(0)>>1)-budget { return int64(^uint64(0)>>1) }
	return e.MaterializedRowRefs + budget
}

// BudgetBytes returns charged components, saturating on invalid or overflowing totals.
func (e JoinBuildMemoryEstimate) BudgetBytes() int64 { total, _ := e.budgetBytesChecked(); return total }

func (e JoinBuildMemoryEstimate) FitsBudget(availableBytes int64) bool {
	needed, valid := e.budgetBytesChecked()
	return availableBytes >= 0 && valid && needed <= availableBytes
}

func (e JoinBuildMemoryEstimate) CheckBudget(availableBytes int64) error {
	if availableBytes < 0 { return ErrInvalidJoinBuildMemoryBudget }
	needed, valid := e.budgetBytesChecked()
	if !valid || needed > availableBytes { return fmt.Errorf("%w: need %d bytes, have %d", ErrJoinBuildMemoryBudget, needed, availableBytes) }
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
	if kind < JoinKindInner || kind > JoinKindRightSemi {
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
	if uint64(len(right.rows)) > uint64(int64(^uint64(0)>>1)/24) { return estimate, fmt.Errorf("join materialized row-reference estimate overflow: rows=%d", len(right.rows)) }
	estimate.MaterializedRowRefs = int64(len(right.rows)) * 24
	estimate.HashIndexBase = tableHashIndexBaseBytes
	estimate.Hashable = true
	estimate.CompositeFallbackAt = -1
	if kind == JoinKindRightOuter || kind == JoinKindFullOuter || kind == JoinKindRightAnti || kind == JoinKindRightSemi {
		trackingBytes, sizeErr := tableJoinMatchTrackingBytes(len(right.rows))
		if sizeErr != nil { return JoinBuildMemoryEstimate{}, sizeErr }
		estimate.RightMatchTracking = trackingBytes
	}

	context := NewEvaluationContext()
	// Keep each hash key's distinctness, row count, and simulated slice
	// capacity in one directory. The previous three-map representation
	// duplicated the same string keys and performed independent lookups.
	type bucketEstimate struct {
		length   int
		capacity int
	}
	buckets := make(map[string]bucketEstimate)
	fallbackLength := 0
	fallbackCapacity := 0
	for index, row := range right.rows {
		key, ok, err := tableRowKey(row, rightKeys, context)
		if err != nil {
			return JoinBuildMemoryEstimate{}, fmt.Errorf("build row %d: %w", index, err)
		}
		if !ok {
			if estimate.CompositeFallbackAt < 0 { estimate.CompositeFallbackAt = index }
			estimate.CompositeFallbackRows, err = checkedJoinEstimateAdd(estimate.CompositeFallbackRows, tableHashIndexRowSlotBytes)
			if err != nil { return JoinBuildMemoryEstimate{}, err }
			if fallbackLength == fallbackCapacity {
				nextCapacity, slack := tableSliceGrowthSlack(fallbackCapacity, fallbackLength+1, tableHashIndexRowSlotBytes)
				estimate.CompositeFallbackCapacitySlack, err = checkedJoinEstimateAdd(estimate.CompositeFallbackCapacitySlack, slack)
				if err != nil { return JoinBuildMemoryEstimate{}, err }
				fallbackCapacity = nextCapacity
			}
			fallbackLength++
			continue
		}
		// The production join charges a key once per distinct bucket and one
		// eight-byte row index for every hashable build row.
		bucket, exists := buckets[key]
		if !exists {
			estimate.HashKeyStorage, err = checkedJoinEstimateAdd(estimate.HashKeyStorage, tableHashIndexKeyEntryBytes(key))
			if err != nil { return JoinBuildMemoryEstimate{}, err }
			estimate.HashDistinctKeys++
		}
		estimate.HashBucketEntries, err = checkedJoinEstimateAdd(estimate.HashBucketEntries, tableHashIndexRowSlotBytes)
		if err != nil { return JoinBuildMemoryEstimate{}, err }
		if bucket.length > 0 { estimate.HashDuplicateRows++ }
		if bucket.length+1 > estimate.MaxHashBucketRows { estimate.MaxHashBucketRows = bucket.length+1 }
		if bucket.length == bucket.capacity {
			nextCapacity, slack := tableSliceGrowthSlack(bucket.capacity, bucket.length+1, tableHashIndexRowSlotBytes)
			estimate.HashBucketCapacitySlack, err = checkedJoinEstimateAdd(estimate.HashBucketCapacitySlack, slack)
			if err != nil { return JoinBuildMemoryEstimate{}, err }
			bucket.capacity = nextCapacity
		}
		bucket.length++
		buckets[key] = bucket
	}
	estimate.Hashable = estimate.CompositeFallbackAt < 0
	return estimate, nil
}

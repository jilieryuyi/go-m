package runtime

import "fmt"

// tableResourceKind identifies a deterministic retained-state estimate.
// These estimates feed the shared evaluation byte budget; they are not heap
// measurements and intentionally exclude allocator/runtime overhead.
type tableResourceKind uint8

const (
	tableResourceGroupRetained tableResourceKind = iota + 1
	tableResourceGroupHashIndex
	tableResourceGroupAccumulator
	tableResourceDistinctHashIndex
	tableResourceDistinctFallback
	tableResourceJoinHashIndex
	tableResourceJoinMatchTracking
	tableResourceJoinFallbackIndex
)

// Shared deterministic hash-index accounting constants. These estimate
// logical retained structures, not Go map bucket allocation or growth slack.
const (
	// groupState contains three slice headers (keys, accumulators, and
	// accounted accumulator bytes) on the supported 64-bit Go targets.
	tableGroupStateSlotBytes int64 = 72
	tableHashIndexBaseBytes int64 = 64
	tableHashIndexRowSlotBytes int64 = 8
	tableHashIndexKeyEntryOverheadBytes int64 = 88
	tableJoinMatchTrackingBaseBytes int64 = 64
	tableJoinMatchTrackingSlotBytes int64 = 1
	distinctHashIndexKeyEntryOverheadBytes int64 = 96
)

// tableJoinMatchTrackingBytes estimates a fixed bitmap header plus one byte per build row.
// The arithmetic is checked so estimates remain valid even for adversarial lengths.
func tableJoinMatchTrackingBytes(rowCount int) (int64, error) {
	if rowCount < 0 {
		return 0, fmt.Errorf("negative Join match-tracking row count: %d", rowCount)
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	if uint64(rowCount) > uint64((maxInt64-tableJoinMatchTrackingBaseBytes)/tableJoinMatchTrackingSlotBytes) {
		return 0, fmt.Errorf("Join match-tracking size overflow: rows=%d", rowCount)
	}
	return tableJoinMatchTrackingBaseBytes + int64(rowCount)*tableJoinMatchTrackingSlotBytes, nil
}

// tableHashIndexKeyEntryBytes estimates one logical encoded-key directory
// entry, including the key bytes and a fixed entry/header allowance. It does
// not claim to measure Go map buckets, load-factor slack, or allocator classes.
func tableHashIndexKeyEntryBytes(encoded string) int64 {
	return int64(len(encoded)) + tableHashIndexKeyEntryOverheadBytes
}

func distinctHashIndexKeyEntryBytes(encoded string) int64 {
	return int64(len(encoded)) + distinctHashIndexKeyEntryOverheadBytes
}

// chargeTableResource atomically applies one operator's resource charge to the
// evaluation budget and, only after a successful charge, records the same
// amount in execution statistics. rows is used for retained source-row counts.
func chargeTableResource(context *EvaluationContext, stats *TableExecutionStats, operator string, kind tableResourceKind, bytes, rows int64, nodeIDs ...string) error {
	if bytes < 0 || rows < 0 {
		return fmt.Errorf("negative table resource charge: bytes=%d rows=%d", bytes, rows)
	}
	switch kind {
	case tableResourceGroupRetained, tableResourceGroupHashIndex, tableResourceGroupAccumulator,
		tableResourceDistinctHashIndex, tableResourceDistinctFallback, tableResourceJoinHashIndex,
		tableResourceJoinMatchTracking, tableResourceJoinFallbackIndex:
	default:
		return fmt.Errorf("unknown table resource kind %d", kind)
	}
	if bytes > 0 {
		if context == nil {
			return ErrEvaluationByteLimit
		}
		if err := context.consumeBytes(bytes); err != nil {
			return err
		}
	}
	if stats == nil || (bytes == 0 && rows == 0) {
		return nil
	}
	delta := TableOperatorStats{}
	switch kind {
	case tableResourceGroupRetained:
		delta.GroupRetainedBytes = uint64(bytes)
		delta.GroupRetainedRows = uint64(rows)
	case tableResourceGroupHashIndex:
		delta.GroupHashIndexBytes = uint64(bytes)
	case tableResourceGroupAccumulator:
		delta.GroupAccumulatorBytes = uint64(bytes)
	case tableResourceDistinctHashIndex:
		delta.DistinctHashIndexBytes = uint64(bytes)
	case tableResourceDistinctFallback:
		delta.DistinctFallbackBytes = uint64(bytes)
	case tableResourceJoinHashIndex:
		delta.JoinHashIndexBytes = uint64(bytes)
	case tableResourceJoinMatchTracking:
		delta.JoinMatchTrackingBytes = uint64(bytes)
	case tableResourceJoinFallbackIndex:
		delta.JoinFallbackIndexBytes = uint64(bytes)
	default:
		return fmt.Errorf("unknown table resource kind %d", kind)
	}
	nodeID := ""
	if len(nodeIDs) > 0 { nodeID = nodeIDs[0] }
	stats.addOperatorAtNode(operator, nodeID, delta)
	return nil
}


// tableWorkingSet owns temporary byte-budget reservations for one blocking
// operator invocation. Unlike retained table allocations, these reservations
// are always released when the operator returns, on both success and failure.
type tableWorkingSet struct {
	context *EvaluationContext
	bytes   int64
}

func newTableWorkingSet(context *EvaluationContext) *tableWorkingSet {
	return &tableWorkingSet{context: context}
}

// Reserve charges bytes before the corresponding temporary allocation. A
// failed reservation leaves the working-set balance unchanged.
func (w *tableWorkingSet) Reserve(bytes int64) error {
	if w == nil || w.context == nil {
		return ErrEvaluationByteLimit
	}
	if bytes < 0 {
		return fmt.Errorf("negative table working-set reservation: %d", bytes)
	}
	if bytes == 0 {
		return nil
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	if w.bytes > maxInt64-bytes {
		return fmt.Errorf("table working-set reservation overflow")
	}
	if err := w.context.consumeBytes(bytes); err != nil {
		return err
	}
	w.bytes += bytes
	return nil
}

// ReserveItems safely charges count fixed-size entries without overflowing
// int64 when converting a collection length into a byte estimate.
func (w *tableWorkingSet) ReserveItems(count int, bytesPerItem int64) error {
	if count < 0 || bytesPerItem < 0 {
		return fmt.Errorf("negative table working-set item reservation: count=%d bytesPerItem=%d", count, bytesPerItem)
	}
	if count == 0 || bytesPerItem == 0 { return nil }
	const maxInt64 = int64(^uint64(0) >> 1)
	if uint64(count) > uint64(maxInt64/bytesPerItem) {
		return fmt.Errorf("table working-set item reservation overflow: count=%d bytesPerItem=%d", count, bytesPerItem)
	}
	return w.Reserve(int64(count) * bytesPerItem)
}

// Release is idempotent so callers may safely defer it across all exits.
func (w *tableWorkingSet) Release() {
	if w == nil || w.context == nil || w.bytes == 0 {
		return
	}
	w.context.releaseBytes(w.bytes)
	w.bytes = 0
}


// tableSliceGrowthSlack returns an explicit geometric capacity and the bytes
// for its unused slots. Callers charge the slack before allocating/appending;
// each logical element is charged separately by the owning index.
func tableSliceGrowthSlack(currentCapacity, requiredLength int, elementBytes int64) (int, int64) {
	if requiredLength <= currentCapacity {
		return currentCapacity, 0
	}
	next := currentCapacity
	if next < 1 {
		next = 1
	}
	for next < requiredLength {
		if next > int(^uint(0)>>1)/2 {
			next = requiredLength
			break
		}
		next *= 2
	}
	return next, int64(next-requiredLength) * elementBytes
}

// chargeIncrementalGroupReservation commits the retained group descriptor,
// outer group-state slot, and matching hash-index capacity as one budget
// transaction. No group/index slice is mutated unless the full reservation
// succeeds.
func chargeIncrementalGroupReservation(context *EvaluationContext, stats *TableExecutionStats, groupBytes, indexBytes, accumulatorBytes int64) error {
	if groupBytes < 0 || indexBytes < 0 || accumulatorBytes < 0 {
		return fmt.Errorf("negative incremental group reservation: group=%d index=%d accumulator=%d", groupBytes, indexBytes, accumulatorBytes)
	}
	maxInt64 := int64(^uint64(0) >> 1)
	if groupBytes > maxInt64-indexBytes || groupBytes+indexBytes > maxInt64-accumulatorBytes {
		return fmt.Errorf("incremental group reservation overflow")
	}
	total := groupBytes + indexBytes + accumulatorBytes
	if total > 0 {
		if context == nil { return ErrEvaluationByteLimit }
		if err := context.consumeBytes(total); err != nil { return err }
	}
	if stats != nil && total > 0 {
		stats.addOperator("GroupIncremental", TableOperatorStats{
			GroupRetainedBytes:uint64(groupBytes),
			GroupHashIndexBytes:uint64(indexBytes),
			GroupAccumulatorBytes:uint64(accumulatorBytes),
		})
	}
	return nil
}

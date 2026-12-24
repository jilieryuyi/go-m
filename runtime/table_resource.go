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
// tableKeyEntryBytes estimates encoded-key storage and saturates when the
// string length plus its fixed entry overhead cannot be represented as int64.
func tableKeyEntryBytes(encodedLength int, overhead int64) int64 {
	const maxInt64 = int64(^uint64(0) >> 1)
	if encodedLength < 0 || overhead < 0 || uint64(encodedLength) > uint64(maxInt64-overhead) { return maxInt64 }
	return int64(encodedLength) + overhead
}

func tableHashIndexKeyEntryBytes(encoded string) int64 { return tableKeyEntryBytes(len(encoded), tableHashIndexKeyEntryOverheadBytes) }
func distinctHashIndexKeyEntryBytes(encoded string) int64 { return tableKeyEntryBytes(len(encoded), distinctHashIndexKeyEntryOverheadBytes) }

// tableRetainedRowBytes converts a retained row count into its byte estimate
// without overflowing when a streaming operator rebinds to a new context.
func tableRetainedRowBytes(rowCount int) (int64, error) {
	if rowCount < 0 { return 0, fmt.Errorf("negative retained table row count: %d", rowCount) }
	const maxInt64 = int64(^uint64(0) >> 1)
	if uint64(rowCount) > uint64(maxInt64/24) { return 0, fmt.Errorf("retained table row estimate overflow: rows=%d", rowCount) }
	return int64(rowCount) * 24, nil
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
	reservation *retainedByteReservation
}

func newTableWorkingSet(context *EvaluationContext) *tableWorkingSet {
	return &tableWorkingSet{reservation: newRetainedByteReservation(context)}
}

// Reserve charges bytes before the corresponding temporary allocation. A
// failed reservation leaves the working-set balance unchanged.
func (w *tableWorkingSet) Reserve(bytes int64) error {
	if w == nil || w.reservation == nil || w.reservation.Context() == nil {
		return ErrEvaluationByteLimit
	}
	return w.reservation.Reserve(bytes)
}

// ReserveItems safely charges count fixed-size entries without overflowing
// int64 when converting a collection length into a byte estimate.
func (w *tableWorkingSet) ReserveItems(count int, bytesPerItem int64) error {
	if count < 0 || bytesPerItem < 0 {
		return fmt.Errorf("negative table working-set item reservation: count=%d bytesPerItem=%d", count, bytesPerItem)
	}
	if count == 0 || bytesPerItem == 0 { return w.Reserve(0) }
	const maxInt64 = int64(^uint64(0) >> 1)
	if uint64(count) > uint64(maxInt64/bytesPerItem) {
		return fmt.Errorf("table working-set item reservation overflow: count=%d bytesPerItem=%d", count, bytesPerItem)
	}
	return w.Reserve(int64(count) * bytesPerItem)
}

// ReleaseBytes returns part of the working set's reservation while keeping
// the owner active for subsequent allocations.
func (w *tableWorkingSet) ReleaseBytes(bytes int64) error {
	if w == nil || w.reservation == nil || w.reservation.Context() == nil {
		return ErrEvaluationByteLimit
	}
	return w.reservation.ReleaseBytes(bytes)
}

// Release is idempotent so callers may safely defer it across all exits.
func (w *tableWorkingSet) Release() error {
	if w == nil || w.reservation == nil { return nil }
	return w.reservation.Release()
}


// tableIndexAppendReservation computes the charge for appending one logical
// index entry, including the unused capacity introduced by geometric growth.
// It saturates on overflow so the subsequent reservation fails closed.
func tableIndexAppendReservation(currentLength, currentCapacity int, elementBytes int64) (int, int64, error) {
	if currentLength < 0 || currentCapacity < 0 || currentLength > currentCapacity || elementBytes < 0 {
		return currentCapacity, 0, fmt.Errorf("invalid table index append estimate: length=%d capacity=%d elementBytes=%d", currentLength, currentCapacity, elementBytes)
	}
	if currentLength < currentCapacity {
		return currentCapacity, elementBytes, nil
	}
	if currentLength == int(^uint(0)>>1) {
		return currentCapacity, int64(^uint64(0) >> 1), fmt.Errorf("table index append length overflow")
	}
	nextCapacity, slackBytes := tableSliceGrowthSlack(currentCapacity, currentLength+1, elementBytes)
	const maxInt64 = int64(^uint64(0) >> 1)
	if slackBytes > maxInt64-elementBytes {
		return nextCapacity, maxInt64, nil
	}
	return nextCapacity, elementBytes + slackBytes, nil
}

// tableSliceGrowthSlack returns an explicit geometric capacity and the bytes
// for its unused slots. Callers charge the slack before allocating/appending;
// each logical element is charged separately by the owning index.
func tableSliceGrowthSlack(currentCapacity, requiredLength int, elementBytes int64) (int, int64) {
	const maxInt64 = int64(^uint64(0) >> 1)
	if requiredLength <= currentCapacity {
		if elementBytes < 0 {
			// Invalid estimates still fail closed, but do not invent capacity
			// growth when the existing slice already satisfies the request.
			return currentCapacity, maxInt64
		}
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
	if elementBytes < 0 {
		// An invalid estimate must not leave only a near-exact capacity
		// when the geometric growth lands within two slots of the request.
		// Advance one more growth step so the saturated estimate covers
		// meaningful retained slack rather than a tiny boundary remainder.
		if next-requiredLength <= 2 && next <= int(^uint(0)>>1)/2 {
			next *= 2
		}
		return next, maxInt64
	}
	slackSlots := uint64(next - requiredLength)
	if slackSlots == 0 || elementBytes == 0 {
		return next, 0
	}
	if slackSlots > uint64(maxInt64)/uint64(elementBytes) {
		return next, maxInt64
	}
	return next, int64(slackSlots * uint64(elementBytes))
}

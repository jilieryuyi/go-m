package runtime

import (
	"fmt"
	"math"
	"slices"
)

// TableJoinStatisticsDelta describes exact observed row changes. For every
// currently complete key vector, both maps must contain an entry (an empty
// map means no changes for that vector). Values are the same canonical tokens
// used by TableJoinStatistics.KeyFrequencyByValue.
type TableJoinStatisticsDelta struct {
	RowsAdded uint64
	RowsRemoved uint64
	AddedKeyFrequencyByValue map[string]map[string]uint64
	RemovedKeyFrequencyByValue map[string]map[string]uint64
}

// ApplyTableJoinStatisticsDelta applies exact observed changes to a detached
// statistics value. It refuses incomplete deltas, underflow, overflow, and
// any result whose per-vector frequencies do not sum to the new row count.
func ApplyTableJoinStatisticsDelta(current TableJoinStatistics, delta TableJoinStatisticsDelta) (TableJoinStatistics, error) {
	return applyTableJoinStatisticsDelta(current, delta, false)
}

// applyTableJoinStatisticsDelta uses copy-on-write for immutable catalog
// snapshots. When shareUnchanged is true, unchanged nested distributions and
// key vectors remain shared with current; changed distributions are detached
// before mutation. The caller must ensure current is an immutable catalog view.
type tableJoinStatisticsDeltaWorkspace struct {
	initialized bool
	ownedDistributions map[string]struct{}
	ownedHistograms map[string]struct{}
	deferHistograms bool
	pendingRemovedHistogramCounts map[string]map[uint64]uint64
	pendingAddedHistogramCounts map[string]map[uint64]uint64
	oldFrequencies []uint64
	newFrequencies []uint64
}

func applyTableJoinStatisticsDelta(current TableJoinStatistics, delta TableJoinStatisticsDelta, shareUnchanged bool) (TableJoinStatistics, error) {
	return applyTableJoinStatisticsDeltaWithWorkspace(current, delta, shareUnchanged, nil)
}

// applyTableJoinStatisticsDeltaWithWorkspace reuses the private mutable payload
// accumulated by one ordered Catalog batch. The first successful non-no-op
// delta detaches the outer maps; each distribution is detached only on its
// first change. The workspace must never escape the batch or be published
// before the final result is complete.
func applyTableJoinStatisticsDeltaWithWorkspace(
	current TableJoinStatistics,
	delta TableJoinStatisticsDelta,
	shareUnchanged bool,
	workspace *tableJoinStatisticsDeltaWorkspace,
) (TableJoinStatistics, error) {
	// Catalog snapshots have already passed full validation at publication
	// and are immutable. The private copy-on-write path validates only changed
	// distributions; the public path must validate arbitrary caller input.
	if !shareUnchanged {
		if err := ValidateTableJoinStatistics(current); err != nil {
			return TableJoinStatistics{}, fmt.Errorf("current join statistics are invalid: %w", err)
		}
	}

	// A catalog no-op still advances the source version and catalog revision,
	// but its immutable statistics payload can be shared wholesale. Validate
	// the complete delta shape before returning so missing or extra vectors do
	// not become silently accepted merely because all row changes are zero.
	if !shareUnchanged && delta.RowsAdded == 0 && delta.RowsRemoved == 0 {
		vectorCount := len(current.CompleteKeyVectors)
		if len(delta.AddedKeyFrequencyByValue) != vectorCount || len(delta.RemovedKeyFrequencyByValue) != vectorCount {
			return TableJoinStatistics{}, fmt.Errorf("statistics delta must contain exactly %d complete key vectors", vectorCount)
		}
		for _, vector := range current.CompleteKeyVectors {
			key := joinOrderKeyName(vector)
			added, hasAdded := delta.AddedKeyFrequencyByValue[key]
			removed, hasRemoved := delta.RemovedKeyFrequencyByValue[key]
			if !hasAdded || !hasRemoved {
				return TableJoinStatistics{}, fmt.Errorf("statistics delta must include add and remove distributions for complete key vector %q", key)
			}
			if len(added) != 0 || len(removed) != 0 {
				return TableJoinStatistics{}, fmt.Errorf("zero-row statistics delta contains frequency changes for complete key vector %q", key)
			}
		}
		// The public API promises a detached result. Clone once after validating
		// the complete no-op shape instead of entering the per-vector mutation
		// and histogram maintenance loop.
		return cloneTableJoinStatistics(current), nil
	}

	if shareUnchanged && delta.RowsAdded == 0 && delta.RowsRemoved == 0 {
		vectorCount := len(current.CompleteKeyVectors)
		if len(delta.AddedKeyFrequencyByValue) != vectorCount || len(delta.RemovedKeyFrequencyByValue) != vectorCount {
			return TableJoinStatistics{}, fmt.Errorf("statistics delta must contain exactly %d complete key vectors", vectorCount)
		}
		for _, vector := range current.CompleteKeyVectors {
			key := joinOrderKeyName(vector)
			added, hasAdded := delta.AddedKeyFrequencyByValue[key]
			removed, hasRemoved := delta.RemovedKeyFrequencyByValue[key]
			if !hasAdded || !hasRemoved {
				return TableJoinStatistics{}, fmt.Errorf("statistics delta must include add and remove distributions for complete key vector %q", key)
			}
			if len(added) != 0 || len(removed) != 0 {
				return TableJoinStatistics{}, fmt.Errorf("zero-row statistics delta contains frequency changes for complete key vector %q", key)
			}
		}
		return current, nil
	}

	var result TableJoinStatistics
	reuseWorkspace := shareUnchanged && workspace != nil && workspace.initialized
	if reuseWorkspace {
		// All mutable maps and changed distributions in current belong to this
		// batch workspace; no catalog snapshot or external caller can observe it.
		result = current
	} else if shareUnchanged {
		result = TableJoinStatistics{
			Relation: JoinOrderRelation{Name: current.Relation.Name, Rows: current.Relation.Rows},
			CompleteKeyVectors: current.CompleteKeyVectors,
		}
	} else {
		result = cloneTableJoinStatistics(current)
	}
	cloneCounts := func(source map[string]uint64) map[string]uint64 {
		if source == nil { return nil }
		result := make(map[string]uint64, len(source))
		for key, value := range source { result[key] = value }
		return result
	}
	cloneHistograms := func(source map[string][]uint64) map[string][]uint64 {
		if source == nil { return nil }
		result := make(map[string][]uint64, len(source))
		for key, values := range source { result[key] = values }
		return result
	}
	cloneDistributions := func(source map[string]map[string]uint64) map[string]map[string]uint64 {
		if source == nil { return nil }
		result := make(map[string]map[string]uint64, len(source))
		for key, values := range source { result[key] = values }
		return result
	}
	if shareUnchanged && !reuseWorkspace {
		result.Relation.DistinctKeys = cloneCounts(current.Relation.DistinctKeys)
		result.Relation.MaxKeyFrequency = cloneCounts(current.Relation.MaxKeyFrequency)
		result.Relation.KeyFrequencyHistogram = cloneHistograms(current.Relation.KeyFrequencyHistogram)
		result.Relation.KeyFrequencyByValue = cloneDistributions(current.Relation.KeyFrequencyByValue)
	}
	if workspace != nil && workspace.ownedDistributions == nil {
		workspace.ownedDistributions = make(map[string]struct{}, len(result.CompleteKeyVectors))
	}
	if workspace != nil && workspace.ownedHistograms == nil {
		workspace.ownedHistograms = make(map[string]struct{}, len(result.CompleteKeyVectors))
	}
	if result.Relation.DistinctKeys == nil { result.Relation.DistinctKeys = make(map[string]uint64) }
	if result.Relation.MaxKeyFrequency == nil { result.Relation.MaxKeyFrequency = make(map[string]uint64) }
	if result.Relation.KeyFrequencyHistogram == nil { result.Relation.KeyFrequencyHistogram = make(map[string][]uint64) }
	if result.Relation.KeyFrequencyByValue == nil { result.Relation.KeyFrequencyByValue = make(map[string]map[string]uint64) }

	if delta.RowsRemoved > result.Relation.Rows {
		return TableJoinStatistics{}, fmt.Errorf("statistics delta removes %d rows from relation with %d rows", delta.RowsRemoved, result.Relation.Rows)
	}
	remaining := result.Relation.Rows - delta.RowsRemoved
	if math.MaxUint64-remaining < delta.RowsAdded {
		return TableJoinStatistics{}, fmt.Errorf("statistics row count overflow")
	}
	newRows := remaining + delta.RowsAdded

	// Every complete vector must be represented in both delta maps. Once
	// that is true, equal map/vector cardinalities also prove there are no
	// extra unknown keys, without allocating a temporary membership map.
	vectorCount := len(result.CompleteKeyVectors)
	if len(delta.AddedKeyFrequencyByValue) != vectorCount ||
		len(delta.RemovedKeyFrequencyByValue) != vectorCount {
		return TableJoinStatistics{}, fmt.Errorf("statistics delta must contain exactly %d complete key vectors", vectorCount)
	}

	for _, vector := range result.CompleteKeyVectors {
		key := joinOrderKeyName(vector)
		added, hasAdded := delta.AddedKeyFrequencyByValue[key]
		removed, hasRemoved := delta.RemovedKeyFrequencyByValue[key]
		if !hasAdded || !hasRemoved {
			return TableJoinStatistics{}, fmt.Errorf("statistics delta must include add and remove distributions for complete key vector %q", key)
		}
		if shareUnchanged && len(added) == 0 && len(removed) == 0 && delta.RowsAdded == 0 && delta.RowsRemoved == 0 {
			if newRows != current.Relation.Rows {
				return TableJoinStatistics{}, fmt.Errorf("statistics delta changes row count from %d to %d but leaves complete key vector %q unchanged", current.Relation.Rows, newRows, key)
			}
			continue
		}
		buckets := result.Relation.KeyFrequencyByValue[key]
		if buckets == nil && result.Relation.Rows != 0 {
			return TableJoinStatistics{}, fmt.Errorf("complete key vector %q has no current frequency map", key)
		}
		if shareUnchanged {
			alreadyOwned := false
			if workspace != nil {
				_, alreadyOwned = workspace.ownedDistributions[key]
			}
			if !alreadyOwned {
				detached := make(map[string]uint64, len(buckets)+len(added))
				for token, count := range buckets { detached[token] = count }
				buckets = detached
			}
		}
		// Capture old frequencies without building a union set. Tokens present
		// in both maps are visited once through added; removed-only tokens are
		// appended in the second pass.
		var oldFrequencies []uint64
		if workspace != nil {
			oldFrequencies = workspace.oldFrequencies[:0]
		} else {
			oldFrequencies = make([]uint64, 0, len(added)+len(removed))
		}
		for token := range added {
			if count := buckets[token]; count > 0 { oldFrequencies = append(oldFrequencies, count) }
		}
		for token := range removed {
			if _, alsoAdded := added[token]; alsoAdded { continue }
			if count := buckets[token]; count > 0 { oldFrequencies = append(oldFrequencies, count) }
		}
		var removedTotal, addedTotal uint64
		for token, count := range removed {
			if count == 0 {
				return TableJoinStatistics{}, fmt.Errorf("removed frequency for key vector %q token %q must be positive", key, token)
			}
			if math.MaxUint64-removedTotal < count {
				return TableJoinStatistics{}, fmt.Errorf("removed frequency total overflows for key vector %q", key)
			}
			removedTotal += count
			existing := buckets[token]
			if count > existing {
				return TableJoinStatistics{}, fmt.Errorf("statistics delta removes %d occurrences of token %q from bucket of %d", count, token, existing)
			}
			if count == existing { delete(buckets, token) } else { buckets[token] = existing - count }
		}
		for token, count := range added {
			if count == 0 {
				return TableJoinStatistics{}, fmt.Errorf("added frequency for key vector %q token %q must be positive", key, token)
			}
			if math.MaxUint64-addedTotal < count {
				return TableJoinStatistics{}, fmt.Errorf("added frequency total overflows for key vector %q", key)
			}
			addedTotal += count
			existing := buckets[token]
			if math.MaxUint64-existing < count {
				return TableJoinStatistics{}, fmt.Errorf("statistics frequency overflow for key vector %q token %q", key, token)
			}
			buckets[token] = existing + count
		}
		if removedTotal != delta.RowsRemoved || addedTotal != delta.RowsAdded {
			return TableJoinStatistics{}, fmt.Errorf("statistics delta for key vector %q removes/adds %d/%d rows; expected %d/%d", key, removedTotal, addedTotal, delta.RowsRemoved, delta.RowsAdded)
		}
		result.Relation.KeyFrequencyByValue[key] = buckets
		if workspace != nil {
			workspace.ownedDistributions[key] = struct{}{}
		}
		result.Relation.DistinctKeys[key] = uint64(len(buckets))
		var newFrequencies []uint64
		if workspace != nil {
			newFrequencies = workspace.newFrequencies[:0]
		} else {
			newFrequencies = make([]uint64, 0, len(added)+len(removed))
		}
		for token := range added {
			if count := buckets[token]; count > 0 { newFrequencies = append(newFrequencies, count) }
		}
		for token := range removed {
			if _, alsoAdded := added[token]; alsoAdded { continue }
			if count := buckets[token]; count > 0 { newFrequencies = append(newFrequencies, count) }
		}
		if workspace != nil {
			workspace.oldFrequencies = oldFrequencies
			workspace.newFrequencies = newFrequencies
		}
		if shareUnchanged && workspace != nil && workspace.deferHistograms {
			// Keep the published histogram untouched throughout the batch.
			// Accumulate frequency multiplicities and cancel opposing events
			// immediately, bounding retained event state by distinct frequencies.
			if workspace.pendingRemovedHistogramCounts == nil {
				workspace.pendingRemovedHistogramCounts = make(map[string]map[uint64]uint64, len(result.CompleteKeyVectors))
				workspace.pendingAddedHistogramCounts = make(map[string]map[uint64]uint64, len(result.CompleteKeyVectors))
			}
			removedCounts := workspace.pendingRemovedHistogramCounts[key]
			if removedCounts == nil {
				removedCounts = make(map[uint64]uint64)
				workspace.pendingRemovedHistogramCounts[key] = removedCounts
			}
			addedCounts := workspace.pendingAddedHistogramCounts[key]
			if addedCounts == nil {
				addedCounts = make(map[uint64]uint64)
				workspace.pendingAddedHistogramCounts[key] = addedCounts
			}
			for _, frequency := range oldFrequencies {
				if err := recordJoinHistogramFrequencyEvent(removedCounts, addedCounts, frequency); err != nil {
					return TableJoinStatistics{}, fmt.Errorf("record removed histogram frequency for key vector %q: %w", key, err)
				}
			}
			for _, frequency := range newFrequencies {
				if err := recordJoinHistogramFrequencyEvent(addedCounts, removedCounts, frequency); err != nil {
					return TableJoinStatistics{}, fmt.Errorf("record added histogram frequency for key vector %q: %w", key, err)
				}
			}
		} else {
			var histogram []uint64
			if shareUnchanged && workspace != nil {
				// The first change to a vector detaches its immutable snapshot
				// histogram. Later deltas compact and merge in that private array.
				if _, owned := workspace.ownedHistograms[key]; !owned {
					existing := result.Relation.KeyFrequencyHistogram[key]
					detached := make([]uint64, len(existing), len(existing)+len(newFrequencies))
					copy(detached, existing)
					result.Relation.KeyFrequencyHistogram[key] = detached
					workspace.ownedHistograms[key] = struct{}{}
				}
				histogram = mergeJoinFrequencyHistogramInPlace(
					result.Relation.KeyFrequencyHistogram[key], oldFrequencies, newFrequencies,
				)
			} else {
				histogram = mergeJoinFrequencyHistogram(
					result.Relation.KeyFrequencyHistogram[key], oldFrequencies, newFrequencies,
				)
			}
			var maximum uint64
			if len(histogram) > 0 { maximum = histogram[0] }
			result.Relation.KeyFrequencyHistogram[key] = histogram
			result.Relation.MaxKeyFrequency[key] = maximum
		}
	}
	result.Relation.Rows = newRows
	if workspace != nil {
		workspace.initialized = true
	}
	// Every changed vector has had its bucket totals, histogram, distinct
	// count, and maximum recomputed above. Unchanged vectors are safe to reuse
	// only when the relation row count is unchanged. Thus the trusted catalog
	// path preserves the validated snapshot invariants without a second
	// whole-snapshot histogram sort.
	if !shareUnchanged {
		if err := ValidateTableJoinStatistics(result); err != nil {
			return TableJoinStatistics{}, fmt.Errorf("updated join statistics are invalid: %w", err)
		}
	}
	return result, nil
}




// finalizeTableJoinStatisticsDeltaWorkspaceHistograms applies all frequency
// changes accumulated by an ordered catalog batch in one merge per key vector.
// Until this function runs, the workspace result's histograms still reference
// the original immutable snapshot and must not be published.
func finalizeTableJoinStatisticsDeltaWorkspaceHistograms(
	statistics *TableJoinStatistics,
	workspace *tableJoinStatisticsDeltaWorkspace,
) error {
	if statistics == nil || workspace == nil || !workspace.deferHistograms {
		return nil
	}
	for key, removedCounts := range workspace.pendingRemovedHistogramCounts {
		addedCounts := workspace.pendingAddedHistogramCounts[key]
		// Online event cancellation can leave an allocated but empty pair of
		// maps. In that case the snapshot histogram is still exact: keep sharing
		// its immutable backing array instead of cloning it in the merge helper.
		if len(removedCounts) == 0 && len(addedCounts) == 0 {
			continue
		}
		// Merge compact multiplicities directly. This avoids expanding every
		// event into temporary slices before the final histogram is built.
		histogram, err := mergeJoinFrequencyHistogramCounts(
			statistics.Relation.KeyFrequencyHistogram[key], removedCounts, addedCounts,
		)
		if err != nil {
			return fmt.Errorf("merge histogram events for key vector %q: %w", key, err)
		}
		statistics.Relation.KeyFrequencyHistogram[key] = histogram
		var maximum uint64
		if len(histogram) > 0 {
			maximum = histogram[0]
		}
		statistics.Relation.MaxKeyFrequency[key] = maximum
	}
	return nil
}



// joinHistogramFrequencyCount is a compact sorted-merge input.
type joinHistogramFrequencyCount struct {
	frequency uint64
	count uint64
}

// mergeJoinFrequencyHistogramCounts applies compact removed/added frequency
// multiplicities directly to a descending histogram. It allocates one final
// output slice plus a compact list of distinct added frequencies; it never
// expands the event multisets into per-event temporary slices.
// mergeJoinFrequencyHistogramSingleCounts handles batches with at most one
// distinct removed and added frequency. It avoids building and sorting the
// compact event slices used by the general merge path.
func mergeJoinFrequencyHistogramSingleCounts(
	existing []uint64,
	removed, added map[uint64]uint64,
) ([]uint64, error) {
	var removedFrequency, removedRemaining uint64
	for frequency, count := range removed {
		if count == 0 {
			return nil, fmt.Errorf("removal frequency %d has zero multiplicity", frequency)
		}
		removedFrequency, removedRemaining = frequency, count
	}
	var addedFrequency, addedCount uint64
	for frequency, count := range added {
		if count == 0 {
			return nil, fmt.Errorf("addition frequency %d has zero multiplicity", frequency)
		}
		addedFrequency, addedCount = frequency, count
	}
	maxInt := int(^uint(0) >> 1)
	if removedRemaining > uint64(len(existing)) {
		return nil, fmt.Errorf("removed histogram event count %d exceeds existing histogram length %d", removedRemaining, len(existing))
	}
	removedCount := int(removedRemaining)
	if addedCount > uint64(maxInt-(len(existing)-removedCount)) {
		return nil, fmt.Errorf("final histogram length exceeds maximum slice length")
	}
	merged := make([]uint64, 0, len(existing)-removedCount+int(addedCount))
	addedInserted := addedCount == 0
	for _, frequency := range existing {
		if removedRemaining > 0 && frequency == removedFrequency {
			removedRemaining--
			continue
		}
		if !addedInserted && frequency < addedFrequency {
			for count := uint64(0); count < addedCount; count++ {
				merged = append(merged, addedFrequency)
			}
			addedInserted = true
		}
		merged = append(merged, frequency)
	}
	if removedRemaining != 0 {
		return nil, fmt.Errorf("removal frequency %d exceeds existing histogram multiplicity", removedFrequency)
	}
	if !addedInserted {
		for count := uint64(0); count < addedCount; count++ {
			merged = append(merged, addedFrequency)
		}
	}
	return merged, nil
}

func mergeJoinFrequencyHistogramCounts(existing []uint64, removed, added map[uint64]uint64) ([]uint64, error) {
	// A no-op delta must still return an owned slice, but it does not need
	// compact event lists, a merge cursor, or per-element append work.
	if len(removed) == 0 && len(added) == 0 {
		return slices.Clone(existing), nil
	}

	// If every removal is exactly canceled by an addition at the same
	// frequency, the logical histogram is unchanged. Validate multiplicities
	// before taking the detached-copy fast path.
	if len(removed) == len(added) {
		identical := true
		for frequency, count := range removed {
			if count == 0 {
				return nil, fmt.Errorf("removal frequency %d has zero multiplicity", frequency)
			}
			if added[frequency] != count {
				identical = false
			}
		}
		for frequency, count := range added {
			if count == 0 {
				return nil, fmt.Errorf("addition frequency %d has zero multiplicity", frequency)
			}
			if removed[frequency] != count {
				identical = false
			}
		}
		if identical {
			return slices.Clone(existing), nil
		}
	}

	if len(removed) <= 1 && len(added) <= 1 {
		return mergeJoinFrequencyHistogramSingleCounts(existing, removed, added)
	}

	maxInt := int(^uint(0) >> 1)
	removedFrequencies := make([]joinHistogramFrequencyCount, 0, len(removed))
	addedFrequencies := make([]joinHistogramFrequencyCount, 0, len(added))
	removedTotal, addedTotal := 0, 0
	for frequency, count := range removed {
		if count == 0 {
			return nil, fmt.Errorf("removal frequency %d has zero multiplicity", frequency)
		}
		if count > uint64(maxInt-removedTotal) {
			return nil, fmt.Errorf("removed histogram event count exceeds maximum slice length")
		}
		removedTotal += int(count)
		removedFrequencies = append(removedFrequencies, joinHistogramFrequencyCount{frequency: frequency, count: count})
	}
	for frequency, count := range added {
		if count == 0 {
			return nil, fmt.Errorf("addition frequency %d has zero multiplicity", frequency)
		}
		if count > uint64(maxInt-addedTotal) {
			return nil, fmt.Errorf("added histogram event count exceeds maximum slice length")
		}
		addedTotal += int(count)
		addedFrequencies = append(addedFrequencies, joinHistogramFrequencyCount{frequency: frequency, count: count})
	}
	if removedTotal > len(existing) {
		return nil, fmt.Errorf("removed histogram event count %d exceeds existing histogram length %d", removedTotal, len(existing))
	}
	if addedTotal > maxInt-(len(existing)-removedTotal) {
		return nil, fmt.Errorf("final histogram length exceeds maximum slice length")
	}
	sortCounts := func(values []joinHistogramFrequencyCount) {
		// A zero- or one-entry frequency set is already ordered. Avoid the
		// sorting machinery on the common low-cardinality batch path.
		if len(values) < 2 {
			return
		}
		slices.SortFunc(values, func(a, b joinHistogramFrequencyCount) int {
			return compareUint64Descending(a.frequency, b.frequency)
		})
	}
	sortCounts(removedFrequencies)
	sortCounts(addedFrequencies)

	// Stream retained source frequencies while consuming the sorted removal
	// multiset. No full-size retained copy or per-event expansion is needed.
	existingIndex, removedIndex := 0, 0
	removedRemaining := uint64(0)
	if len(removedFrequencies) > 0 {
		removedRemaining = removedFrequencies[0].count
	}
	nextRetained := func() (uint64, bool, error) {
		for existingIndex < len(existing) {
			frequency := existing[existingIndex]
			existingIndex++
			for removedIndex < len(removedFrequencies) && removedFrequencies[removedIndex].frequency > frequency {
				return 0, false, fmt.Errorf("removal frequency %d is absent from existing histogram", removedFrequencies[removedIndex].frequency)
			}
			if removedIndex < len(removedFrequencies) && removedFrequencies[removedIndex].frequency == frequency {
				removedRemaining--
				if removedRemaining == 0 {
					removedIndex++
					if removedIndex < len(removedFrequencies) {
						removedRemaining = removedFrequencies[removedIndex].count
					}
				}
				continue
			}
			return frequency, true, nil
		}
		if removedIndex < len(removedFrequencies) {
			return 0, false, fmt.Errorf("removal frequency %d exceeds existing histogram multiplicity", removedFrequencies[removedIndex].frequency)
		}
		return 0, false, nil
	}

	merged := make([]uint64, 0, len(existing)-removedTotal+addedTotal)
	retainedFrequency, hasRetained, err := nextRetained()
	if err != nil {
		return nil, err
	}
	addedIndex := 0
	addedRemaining := uint64(0)
	if len(addedFrequencies) > 0 {
		addedRemaining = addedFrequencies[0].count
	}
	for hasRetained && addedIndex < len(addedFrequencies) {
		if retainedFrequency >= addedFrequencies[addedIndex].frequency {
			merged = append(merged, retainedFrequency)
			retainedFrequency, hasRetained, err = nextRetained()
			if err != nil { return nil, err }
			continue
		}
		merged = append(merged, addedFrequencies[addedIndex].frequency)
		addedRemaining--
		if addedRemaining == 0 {
			addedIndex++
			if addedIndex < len(addedFrequencies) {
				addedRemaining = addedFrequencies[addedIndex].count
			}
		}
	}
	if hasRetained {
		merged = append(merged, retainedFrequency)
		for {
			frequency, ok, nextErr := nextRetained()
			if nextErr != nil { return nil, nextErr }
			if !ok { break }
			merged = append(merged, frequency)
		}
	}
	for addedIndex < len(addedFrequencies) {
		merged = append(merged, addedFrequencies[addedIndex].frequency)
		addedRemaining--
		if addedRemaining == 0 {
			addedIndex++
			if addedIndex < len(addedFrequencies) {
				addedRemaining = addedFrequencies[addedIndex].count
			}
		}
	}
	return merged, nil
}

// recordJoinHistogramFrequencyEvent records one removed or added frequency
// while canceling an opposing event immediately. The maps hold multiplicities,
// so repeated intermediate frequencies consume one counter rather than one
// retained slice element per delta.
func recordJoinHistogramFrequencyEvent(primary, opposing map[uint64]uint64, frequency uint64) error {
	if opposing[frequency] > 0 {
		if opposing[frequency] == 1 {
			delete(opposing, frequency)
		} else {
			opposing[frequency]--
		}
		return nil
	}
	if primary[frequency] == math.MaxUint64 {
		return fmt.Errorf("histogram frequency event count overflow for frequency %d", frequency)
	}
	primary[frequency]++
	return nil
}

// expandJoinHistogramFrequencyCounts materializes the compact net event map
// for the final sorted histogram merge. Its output is batch-owned scratch data.
func expandJoinHistogramFrequencyCounts(counts map[uint64]uint64) ([]uint64, error) {
	maxInt := int(^uint(0) >> 1)
	total := 0
	for _, count := range counts {
		if count > uint64(maxInt-total) {
			return nil, fmt.Errorf("histogram event count exceeds maximum slice length")
		}
		total += int(count)
	}
	values := make([]uint64, 0, total)
	for frequency, count := range counts {
		for i := uint64(0); i < count; i++ {
			values = append(values, frequency)
		}
	}
	return values, nil
}

// cancelJoinFrequencyHistogramChanges removes equal frequency events from the
// removed and added multisets. Both inputs are sorted in descending order;
// returned slices reuse their input storage.
func cancelJoinFrequencyHistogramChanges(removed, added []uint64) ([]uint64, []uint64) {
	if len(removed) == 0 {
		return removed, added
	}
	if len(added) == 0 {
		return removed, added
	}
	if !isUint64Descending(removed) {
		slices.SortFunc(removed, compareUint64Descending)
	}
	if !isUint64Descending(added) {
		slices.SortFunc(added, compareUint64Descending)
	}
	removedWrite, addedWrite := 0, 0
	for removedRead, addedRead := 0, 0; removedRead < len(removed) && addedRead < len(added); {
		switch {
		case removed[removedRead] == added[addedRead]:
			removedRead++
			addedRead++
		case removed[removedRead] > added[addedRead]:
			removed[removedWrite] = removed[removedRead]
			removedWrite++
			removedRead++
		default:
			added[addedWrite] = added[addedRead]
			addedWrite++
			addedRead++
		}
		if removedRead == len(removed) {
			for ; addedRead < len(added); addedRead++ {
				added[addedWrite] = added[addedRead]
				addedWrite++
			}
		}
		if addedRead == len(added) {
			for ; removedRead < len(removed); removedRead++ {
				removed[removedWrite] = removed[removedRead]
				removedWrite++
			}
		}
	}
	return removed[:removedWrite], added[:addedWrite]
}

// isUint64Descending avoids invoking the comparison sort when frequency
// buckets are already ordered. This is common for pre-normalized histogram
// inputs and is cheap for the small changed-token lists.
func isUint64Descending(values []uint64) bool {
	for i := 1; i < len(values); i++ {
		if values[i-1] < values[i] {
			return false
		}
	}
	return true
}

func compareUint64Descending(a, b uint64) int {
	if a > b { return -1 }
	if a < b { return 1 }
	return 0
}

// mergeJoinFrequencyHistogram incrementally updates a descending histogram.
// Existing frequencies belonging to changed tokens are removed as a multiset;
// only the replacement frequencies are sorted before a linear merge.
func mergeJoinFrequencyHistogram(existing, removed, added []uint64) []uint64 {
	if len(removed) == 0 && len(added) == 0 {
		return existing
	}
	if !isUint64Descending(removed) {
		slices.SortFunc(removed, compareUint64Descending)
	}
	if !isUint64Descending(added) {
		slices.SortFunc(added, compareUint64Descending)
	}
	if len(removed) == len(added) {
		equal := true
		for i := range removed {
			if removed[i] != added[i] {
				equal = false
				break
			}
		}
		if equal {
			return existing
		}
	}
	// When there are no removals, a disjoint addition range can be copied
	// as two contiguous runs. This avoids the per-element merge comparisons
	// for the common append/prepend cases while retaining detached ownership.
	if len(removed) == 0 && len(added) > 0 && len(existing) > 0 {
		if added[len(added)-1] >= existing[0] {
			merged := make([]uint64, 0, len(existing)+len(added))
			merged = append(merged, added...)
			return append(merged, existing...)
		}
		if added[0] <= existing[len(existing)-1] {
			merged := make([]uint64, 0, len(existing)+len(added))
			merged = append(merged, existing...)
			return append(merged, added...)
		}
	}

	// Merge directly into the final backing array. The previous implementation
	// materialized both a retained slice and a merged slice for every changed
	// histogram; walking the descending source histogram lets us skip removed
	// entries and merge additions in one pass with one output allocation.
	merged := make([]uint64, 0, len(existing)-len(removed)+len(added))
	removeIndex, addIndex := 0, 0
	for existingIndex := 0; existingIndex < len(existing); {
		frequency := existing[existingIndex]
		if removeIndex < len(removed) && frequency == removed[removeIndex] {
			removeIndex++
			existingIndex++
			continue
		}
		if addIndex < len(added) && added[addIndex] > frequency {
			merged = append(merged, added[addIndex])
			addIndex++
			continue
		}
		merged = append(merged, frequency)
		existingIndex++
	}
	merged = append(merged, added[addIndex:]...)
	return merged
}


// mergeJoinFrequencyHistogramInPlace updates a batch-owned descending
// histogram without allocating a replacement slice when its capacity suffices.
// The caller must have detached existing from every published snapshot.
func mergeJoinFrequencyHistogramInPlace(existing, removed, added []uint64) []uint64 {
	if len(removed) == 0 && len(added) == 0 {
		return existing
	}
	if !isUint64Descending(removed) {
		slices.SortFunc(removed, compareUint64Descending)
	}
	if !isUint64Descending(added) {
		slices.SortFunc(added, compareUint64Descending)
	}
	if len(removed) == len(added) {
		equal := true
		for i := range removed {
			if removed[i] != added[i] {
				equal = false
				break
			}
		}
		if equal {
			return existing
		}
	}

	// Compact retained frequencies toward the front. This is safe in-place:
	// the write cursor never advances beyond the read cursor.
	removeIndex, retained := 0, 0
	for _, frequency := range existing {
		if removeIndex < len(removed) && frequency == removed[removeIndex] {
			removeIndex++
			continue
		}
		existing[retained] = frequency
		retained++
	}

	total := retained + len(added)
	if cap(existing) < total {
		// slices.Grow follows the runtime's amortized growth policy, avoiding
		// one exact-size reallocation for every subsequent batch delta.
		existing = slices.Grow(existing[:retained], len(added))
	}
	existing = existing[:total]

	// Merge from the tail so writes never overwrite unread retained values.
	left, right, output := retained-1, len(added)-1, total-1
	for left >= 0 && right >= 0 {
		if existing[left] < added[right] {
			existing[output] = existing[left]
			left--
		} else {
			existing[output] = added[right]
			right--
		}
		output--
	}
	for left >= 0 {
		existing[output] = existing[left]
		left--
		output--
	}
	for right >= 0 {
		existing[output] = added[right]
		right--
		output--
	}
	return existing
}

// CollectTableJoinStatisticsDelta derives an exact delta by scanning the
// actual inserted and deleted row sets. Both tables must provide complete
// statistics for every requested key vector; no selectivity inference occurs.
func CollectTableJoinStatisticsDelta(addedRows, removedRows *Table, keyVectors [][]string, context *EvaluationContext) (TableJoinStatisticsDelta, error) {
	if addedRows == nil || removedRows == nil {
		return TableJoinStatisticsDelta{}, fmt.Errorf("statistics delta collection requires non-nil added and removed tables")
	}
	added, err := CollectTableJoinStatistics(addedRows, "added", keyVectors, context)
	if err != nil { return TableJoinStatisticsDelta{}, fmt.Errorf("collect added-row statistics: %w", err) }
	removed, err := CollectTableJoinStatistics(removedRows, "removed", keyVectors, context)
	if err != nil { return TableJoinStatisticsDelta{}, fmt.Errorf("collect removed-row statistics: %w", err) }
	if len(added.CompleteKeyVectors) != len(keyVectors) || len(removed.CompleteKeyVectors) != len(keyVectors) {
		return TableJoinStatisticsDelta{}, fmt.Errorf("added and removed row sets must have complete statistics for every requested key vector")
	}
	delta := TableJoinStatisticsDelta{
		RowsAdded: added.Relation.Rows,
		RowsRemoved: removed.Relation.Rows,
		AddedKeyFrequencyByValue: make(map[string]map[string]uint64, len(keyVectors)),
		RemovedKeyFrequencyByValue: make(map[string]map[string]uint64, len(keyVectors)),
	}
	for _, vector := range keyVectors {
		key := joinOrderKeyName(vector)
		addedBuckets, addedOK := added.Relation.KeyFrequencyByValue[key]
		removedBuckets, removedOK := removed.Relation.KeyFrequencyByValue[key]
		if !addedOK || !removedOK {
			return TableJoinStatisticsDelta{}, fmt.Errorf("statistics delta is incomplete for key vector %q", key)
		}
		delta.AddedKeyFrequencyByValue[key] = addedBuckets
		delta.RemovedKeyFrequencyByValue[key] = removedBuckets
	}
	return delta, nil
}

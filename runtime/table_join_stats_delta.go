package runtime

import (
	"fmt"
	"math"
	"sort"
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
func applyTableJoinStatisticsDelta(current TableJoinStatistics, delta TableJoinStatisticsDelta, shareUnchanged bool) (TableJoinStatistics, error) {
	// Catalog snapshots have already passed full validation at publication
	// and are immutable. The private copy-on-write path validates only changed
	// distributions; the public path must validate arbitrary caller input.
	if !shareUnchanged {
		if err := ValidateTableJoinStatistics(current); err != nil {
			return TableJoinStatistics{}, fmt.Errorf("current join statistics are invalid: %w", err)
		}
	}

	var result TableJoinStatistics
	if shareUnchanged {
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
	if shareUnchanged {
		result.Relation.DistinctKeys = cloneCounts(current.Relation.DistinctKeys)
		result.Relation.MaxKeyFrequency = cloneCounts(current.Relation.MaxKeyFrequency)
		result.Relation.KeyFrequencyHistogram = cloneHistograms(current.Relation.KeyFrequencyHistogram)
		result.Relation.KeyFrequencyByValue = cloneDistributions(current.Relation.KeyFrequencyByValue)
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
		if shareUnchanged && len(added) == 0 && len(removed) == 0 {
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
			detached := make(map[string]uint64, len(buckets)+len(added))
			for token, count := range buckets { detached[token] = count }
			buckets = detached
		}
		changedTokens := make(map[string]struct{}, len(added)+len(removed))
		for token := range added { changedTokens[token] = struct{}{} }
		for token := range removed { changedTokens[token] = struct{}{} }
		oldFrequencies := make([]uint64, 0, len(changedTokens))
		for token := range changedTokens {
			if count := buckets[token]; count > 0 { oldFrequencies = append(oldFrequencies, count) }
		}
		for token, count := range removed {
			if count == 0 {
				return TableJoinStatistics{}, fmt.Errorf("removed frequency for key vector %q token %q must be positive", key, token)
			}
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
			existing := buckets[token]
			if math.MaxUint64-existing < count {
				return TableJoinStatistics{}, fmt.Errorf("statistics frequency overflow for key vector %q token %q", key, token)
			}
			buckets[token] = existing + count
		}
		var total uint64
		for token, count := range buckets {
			if count == 0 {
				return TableJoinStatistics{}, fmt.Errorf("zero frequency bucket for key vector %q token %q", key, token)
			}
			if math.MaxUint64-total < count {
				return TableJoinStatistics{}, fmt.Errorf("statistics frequency total overflow for key vector %q", key)
			}
			total += count
		}
		if total != newRows {
			return TableJoinStatistics{}, fmt.Errorf("statistics delta for key vector %q covers %d rows; expected %d", key, total, newRows)
		}
		result.Relation.KeyFrequencyByValue[key] = buckets
		result.Relation.DistinctKeys[key] = uint64(len(buckets))
		newFrequencies := make([]uint64, 0, len(changedTokens))
		for token := range changedTokens {
			if count := buckets[token]; count > 0 { newFrequencies = append(newFrequencies, count) }
		}
		histogram := mergeJoinFrequencyHistogram(
			result.Relation.KeyFrequencyHistogram[key], oldFrequencies, newFrequencies,
		)
		var maximum uint64
		if len(histogram) > 0 { maximum = histogram[0] }
		result.Relation.KeyFrequencyHistogram[key] = histogram
		result.Relation.MaxKeyFrequency[key] = maximum
	}
	result.Relation.Rows = newRows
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



// mergeJoinFrequencyHistogram incrementally updates a descending histogram.
// Existing frequencies belonging to changed tokens are removed as a multiset;
// only the replacement frequencies are sorted before a linear merge.
func mergeJoinFrequencyHistogram(existing, removed, added []uint64) []uint64 {
	if len(removed) == 0 && len(added) == 0 {
		return existing
	}
	removeCounts := make(map[uint64]int, len(removed))
	for _, frequency := range removed {
		removeCounts[frequency]++
	}
	retained := make([]uint64, 0, len(existing)-len(removed)+len(added))
	for _, frequency := range existing {
		if removeCounts[frequency] > 0 {
			removeCounts[frequency]--
			continue
		}
		retained = append(retained, frequency)
	}
	sort.Slice(added, func(i, j int) bool { return added[i] > added[j] })
	merged := make([]uint64, 0, len(retained)+len(added))
	i, j := 0, 0
	for i < len(retained) && j < len(added) {
		if retained[i] >= added[j] {
			merged = append(merged, retained[i])
			i++
		} else {
			merged = append(merged, added[j])
			j++
		}
	}
	merged = append(merged, retained[i:]...)
	merged = append(merged, added[j:]...)
	return merged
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

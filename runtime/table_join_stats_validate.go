package runtime

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ValidateTableJoinStatistics checks that every declared complete key vector
// has a self-consistent exact frequency distribution. Incomplete vectors must
// be omitted from all exact-statistics maps; partial histograms are rejected.
func ValidateTableJoinStatistics(statistics TableJoinStatistics) error {
	vectors := make(map[string]struct{}, len(statistics.CompleteKeyVectors))
	for index, vector := range statistics.CompleteKeyVectors {
		if len(vector) == 0 {
			return fmt.Errorf("complete key vector %d must not be empty", index)
		}
		for _, column := range vector {
			if column == "" {
				return fmt.Errorf("complete key vector %d contains an empty column", index)
			}
			if strings.Contains(column, "\x1f") {
				return fmt.Errorf("complete key vector %d column %q contains the reserved composite-key separator", index, column)
			}
		}
		key := joinOrderKeyName(vector)
		if _, exists := vectors[key]; exists {
			return fmt.Errorf("duplicate complete key vector %q", key)
		}
		vectors[key] = struct{}{}
		buckets, ok := statistics.Relation.KeyFrequencyByValue[key]
		if !ok {
			return fmt.Errorf("complete key vector %q has no exact frequency map", key)
		}
		var total uint64
		var maximum uint64
		expectedHistogram := make([]uint64, 0, len(buckets))
		for token, count := range buckets {
			if count == 0 {
				return fmt.Errorf("complete key vector %q has zero frequency for token %q", key, token)
			}
			if math.MaxUint64-total < count {
				return fmt.Errorf("complete key vector %q frequency total overflows", key)
			}
			total += count
			if count > maximum {
				maximum = count
			}
			expectedHistogram = append(expectedHistogram, count)
		}
		if total != statistics.Relation.Rows {
			return fmt.Errorf("complete key vector %q covers %d rows; relation declares %d", key, total, statistics.Relation.Rows)
		}
		if got, ok := statistics.Relation.DistinctKeys[key]; !ok || got != uint64(len(buckets)) {
			return fmt.Errorf("complete key vector %q distinct count is inconsistent", key)
		}
		if got, ok := statistics.Relation.MaxKeyFrequency[key]; !ok || got != maximum {
			return fmt.Errorf("complete key vector %q maximum frequency is inconsistent", key)
		}
		if got, ok := statistics.Relation.KeyFrequencyHistogram[key]; !ok {
			return fmt.Errorf("complete key vector %q has no frequency histogram", key)
		} else {
			sort.Slice(expectedHistogram, func(i, j int) bool { return expectedHistogram[i] > expectedHistogram[j] })
			if !equalUint64Slices(got, expectedHistogram) {
				return fmt.Errorf("complete key vector %q frequency histogram is inconsistent", key)
			}
		}
	}
	if len(statistics.Relation.KeyFrequencyByValue) != len(vectors) ||
		len(statistics.Relation.DistinctKeys) != len(vectors) ||
		len(statistics.Relation.MaxKeyFrequency) != len(vectors) ||
		len(statistics.Relation.KeyFrequencyHistogram) != len(vectors) {
		return fmt.Errorf("exact-statistics maps contain unknown or incomplete key vectors")
	}
	return nil
}

func equalUint64Slices(left, right []uint64) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

package runtime

import (
	"math"
	"sort"
)

// JoinStatisticsConfidence describes how strongly a relation's key statistics
// support cardinality estimation.
type JoinStatisticsConfidence uint8

const (
	JoinStatisticsUnavailable JoinStatisticsConfidence = iota
	JoinStatisticsEstimated
	JoinStatisticsExact
)

// JoinStatisticsCoverage summarizes the evidence available for one ordered
// join-key vector. Exact means positive per-value frequencies cover every row.
// Estimated means some aggregate metadata exists but exact frequencies do not.
type JoinStatisticsCoverage struct {
	Confidence JoinStatisticsConfidence
	Rows       uint64
	CoveredRows uint64
	DistinctKeys uint64
	Reason     string
}

// ClassifyJoinOrderKeyStatistics classifies the statistics for an ordered key
// vector without modifying the relation. It never promotes NDV, max-frequency,
// or partial histograms to exact value-frequency evidence.
func ClassifyJoinOrderKeyStatistics(relation JoinOrderRelation, keys []string) JoinStatisticsCoverage {
	if len(keys) == 0 {
		return JoinStatisticsCoverage{Confidence: JoinStatisticsUnavailable, Rows: relation.Rows, Reason: "join key vector is empty"}
	}
	for _, key := range keys {
		if key == "" {
			return JoinStatisticsCoverage{Confidence: JoinStatisticsUnavailable, Rows: relation.Rows, Reason: "join key vector contains an empty column"}
		}
	}
	name := joinOrderKeyName(keys)
	coverage := JoinStatisticsCoverage{Rows: relation.Rows}
	buckets, hasFrequencies := relation.KeyFrequencyByValue[name]
	if hasFrequencies {
		var total uint64
		valid := true
		for _, count := range buckets {
			if count == 0 || math.MaxUint64-total < count {
				valid = false
				break
			}
			total += count
		}
		coverage.CoveredRows = total
		coverage.DistinctKeys = uint64(len(buckets))
		maximum := uint64(0)
		histogram := make([]uint64, 0, len(buckets))
		for _, count := range buckets {
			histogram = append(histogram, count)
			if count > maximum {
				maximum = count
			}
		}
		sort.Slice(histogram, func(i, j int) bool { return histogram[i] > histogram[j] })
		if ndv, ok := relation.DistinctKeys[name]; ok && ndv != uint64(len(buckets)) {
			valid = false
		}
		if maxFrequency, ok := relation.MaxKeyFrequency[name]; ok && maxFrequency != maximum {
			valid = false
		}
		if observed, ok := relation.KeyFrequencyHistogram[name]; ok {
			observedCopy := append([]uint64(nil), observed...)
			sort.Slice(observedCopy, func(i, j int) bool { return observedCopy[i] > observedCopy[j] })
			if !equalUint64Slices(observedCopy, histogram) {
				valid = false
			}
		}
		if valid && total == relation.Rows {
			coverage.Confidence = JoinStatisticsExact
			coverage.Reason = "positive per-value frequencies cover every row and agree with available aggregate statistics"
			return coverage
		}
		coverage.Confidence = JoinStatisticsEstimated
		coverage.Reason = "per-value frequencies are partial, invalid, or conflict with aggregate statistics"
		return coverage
	}
	if _, ok := relation.DistinctKeys[name]; ok {
		coverage.DistinctKeys = relation.DistinctKeys[name]
		coverage.Confidence = JoinStatisticsEstimated
		coverage.Reason = "distinct-key count is available without complete per-value frequencies"
		return coverage
	}
	if _, ok := relation.MaxKeyFrequency[name]; ok {
		coverage.Confidence = JoinStatisticsEstimated
		coverage.Reason = "maximum key frequency is available without complete per-value frequencies"
		return coverage
	}
	if _, ok := relation.KeyFrequencyHistogram[name]; ok {
		coverage.Confidence = JoinStatisticsEstimated
		coverage.Reason = "frequency histogram is available without complete per-value frequencies"
		return coverage
	}
	coverage.Confidence = JoinStatisticsUnavailable
	coverage.Reason = "no statistics were collected for this key vector"
	return coverage
}

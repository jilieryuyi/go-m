package runtime

import (
	"math"
	"math/bits"
	"sort"
	"strings"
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
	// CoverageBasisPoints is the fraction of relation rows represented by
	// supplied per-value frequencies, in the range [0, 10000].
	// It measures row coverage only; Confidence separately captures validity
	// and agreement with aggregate statistics.
	CoverageBasisPoints uint16
	Reason     string
}

// joinStatisticsCoverageBasisPoints converts covered rows to basis points
// without overflowing uint64 during multiplication. A complete distribution
// is 100% covered, including the empty relation case.
func joinStatisticsCoverageBasisPoints(coveredRows, rows uint64, complete bool) uint16 {
	if complete { return 10000 }
	if rows == 0 || coveredRows == 0 { return 0 }
	if coveredRows > rows { coveredRows = rows }
	hi, lo := bits.Mul64(coveredRows, 10000)
	quotient, _ := bits.Div64(hi, lo, rows)
	if quotient > 10000 { quotient = 10000 }
	return uint16(quotient)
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
		if strings.Contains(key, "\x1f") {
			return JoinStatisticsCoverage{Confidence: JoinStatisticsUnavailable, Rows: relation.Rows, Reason: "join key vector contains the reserved composite-key separator"}
		}
	}
	name := joinOrderKeyName(keys)
	coverage := JoinStatisticsCoverage{Rows: relation.Rows}
	buckets, hasFrequencies := relation.KeyFrequencyByValue[name]
	if hasFrequencies {
		var total uint64
		valid := true
		for _, count := range buckets {
			if count == 0 {
				valid = false
				break
			}
			if math.MaxUint64-total < count {
				// Saturate rather than wrap: the reported coverage is still
				// capped at 100%, while confidence remains Estimated.
				total = math.MaxUint64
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
			coverage.CoverageBasisPoints = joinStatisticsCoverageBasisPoints(total, relation.Rows, true)
			coverage.Confidence = JoinStatisticsExact
			coverage.Reason = "positive per-value frequencies cover every row and agree with available aggregate statistics"
			return coverage
		}
		coverage.CoverageBasisPoints = joinStatisticsCoverageBasisPoints(total, relation.Rows, false)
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

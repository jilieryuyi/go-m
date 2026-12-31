package runtime

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

// TestJoinOrderParetoSummarizedDominanceMatchesMeasured exercises the
// summary-assisted predicate against the measured implementation over a
// deterministic population with sparse and dense statistics domains.
func TestJoinOrderParetoSummarizedDominanceMatchesMeasured(t *testing.T) {
	seed := uint64(0x6d2b79f5a4c31e87)
	next := func() uint64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return seed
	}

	const stateCount = 128
	states := make([]joinOrderDPState, stateCount)
	for i := range states {
		state := joinOrderDPState{
			rows:            next()%10000 + 1,
			work:            next()%50000 + 1,
			feedbackApplied: next()%2 == 0,
			distinct:        make(map[string]uint64),
			maxFrequency:    make(map[string]uint64),
			valueFrequency:  make(map[string]map[string]uint64),
		}
		for key := 0; key < 12; key++ {
			if next()%4 != 0 {
				state.distinct[fmt.Sprintf("d%d", key)] = next() % 1000
			}
			if next()%4 != 0 {
				state.maxFrequency[fmt.Sprintf("m%d", key)] = next() % 1000
			}
		}
		for histogram := 0; histogram < 6; histogram++ {
			if next()%4 == 0 {
				continue
			}
			buckets := make(map[string]uint64)
			for bucket := 0; bucket < 8; bucket++ {
				if next()%3 != 0 {
					buckets[fmt.Sprintf("b%d", bucket)] = next() % 1000
				}
			}
			state.valueFrequency[fmt.Sprintf("h%d", histogram)] = buckets
		}
		states[i] = state
	}

	summaries := make([]joinOrderDPStateSummary, len(states))
	for i := range states {
		summaries[i] = summarizeJoinOrderDPState(states[i])
	}

	comparisons := 0
	for left := range states {
		for right := range states {
			if left == right {
				continue
			}
			measured := joinOrderDPStateDominatesMeasured(states[left], states[right], nil)
			summarized := joinOrderDPStateDominatesSummarized(
				states[left], states[right], summaries[left], summaries[right],
			)
			comparisons++
			if measured != summarized {
				t.Fatalf(
					"dominance disagreement for pair (%d,%d): measured=%t summarized=%t left=%+v right=%+v",
					left, right, measured, summarized, summaries[left], summaries[right],
				)
			}
		}
	}
	if comparisons != stateCount*(stateCount-1) {
		t.Fatalf("performed %d comparisons, want %d", comparisons, stateCount*(stateCount-1))
	}
}


// TestJoinOrderParetoSummarizedDominanceMatchesMeasuredAtBoundaries covers
// nil/empty maps, empty nested histograms, zero-valued statistics, and uint64
// boundaries that are easy to miss in randomized fixtures.
func TestJoinOrderParetoSummarizedDominanceMatchesMeasuredAtBoundaries(t *testing.T) {
	states := []joinOrderDPState{
		{},
		{rows: 1, work: 1},
		{rows: math.MaxUint64, work: math.MaxUint64},
		{distinct: map[string]uint64{}},
		{maxFrequency: map[string]uint64{}},
		{valueFrequency: map[string]map[string]uint64{}},
		{valueFrequency: map[string]map[string]uint64{"empty": {}}},
		{
			rows: math.MaxUint64, work: 0,
			distinct: map[string]uint64{"zero": 0, "max": math.MaxUint64},
			maxFrequency: map[string]uint64{"zero": 0, "max": math.MaxUint64},
			valueFrequency: map[string]map[string]uint64{
				"empty": {},
				"limits": {"zero": 0, "max": math.MaxUint64},
			},
		},
		{
			rows: 0, work: math.MaxUint64, feedbackApplied: true,
			distinct: map[string]uint64{"k": 1},
			maxFrequency: map[string]uint64{"k": 1},
			valueFrequency: map[string]map[string]uint64{"h": {"b": 1}},
		},
		{
			rows: 0, work: math.MaxUint64, feedbackApplied: false,
			distinct: map[string]uint64{"k": 1},
			maxFrequency: map[string]uint64{"k": 1},
			valueFrequency: map[string]map[string]uint64{"h": {"b": 1}},
		},
	}

	summaries := make([]joinOrderDPStateSummary, len(states))
	for i := range states {
		summaries[i] = summarizeJoinOrderDPState(states[i])
	}
	for left := range states {
		for right := range states {
			if left == right {
				continue
			}
			measured := joinOrderDPStateDominatesMeasured(states[left], states[right], nil)
			summarized := joinOrderDPStateDominatesSummarized(
				states[left], states[right], summaries[left], summaries[right],
			)
			if measured != summarized {
				t.Errorf("boundary pair (%d,%d): measured=%t summarized=%t", left, right, measured, summarized)
			}
		}
	}
}


func TestJoinOrderSummarizedDominanceUsesFingerprintAsRejectFilterOnly(t *testing.T) {
	left := joinOrderDPState{
		work: 1, rows: 1,
		distinct: map[string]uint64{"a": 2, "b": 2},
		maxFrequency: map[string]uint64{"a": 1, "b": 1},
		valueFrequency: map[string]map[string]uint64{"h": {"x": 2, "y": 3}},
	}
	right := joinOrderDPState{
		work: 2, rows: 2,
		distinct: map[string]uint64{"a": 1, "b": 1},
		maxFrequency: map[string]uint64{"a": 2, "b": 2},
		valueFrequency: map[string]map[string]uint64{"h": {"x": 3, "y": 2}},
	}
	leftSummary := summarizeJoinOrderDPState(left)
	rightSummary := summarizeJoinOrderDPState(right)
	if leftSummary.histogramContentSum == rightSummary.histogramContentSum &&
		leftSummary.histogramContentXOR == rightSummary.histogramContentXOR {
		t.Fatal("fixture requires different histogram content fingerprints")
	}
	if joinOrderDPStateDominatesSummarized(left, right, leftSummary, rightSummary) {
		t.Fatal("different histogram content must reject dominance")
	}

	// Simulate a content-fingerprint collision: equal summary hashes must not
	// bypass the exact nested-map comparison.
	collidingSummary := rightSummary
	collidingSummary.histogramContentSum = leftSummary.histogramContentSum
	collidingSummary.histogramContentXOR = leftSummary.histogramContentXOR
	if joinOrderDPStateDominatesSummarized(left, right, leftSummary, collidingSummary) {
		t.Fatal("matching fingerprints must not bypass exact histogram equality")
	}

	equalHistogram := right
	equalHistogram.valueFrequency = map[string]map[string]uint64{"h": {"x": 2, "y": 3}}
	equalSummary := summarizeJoinOrderDPState(equalHistogram)
	if !joinOrderDPStateDominatesSummarized(left, equalHistogram, leftSummary, equalSummary) {
		t.Fatal("equal exact histograms with improved remaining dimensions should dominate")
	}
}

func TestJoinOrderStatisticKeyFingerprintsAreRejectFiltersOnly(t *testing.T) {
	left := joinOrderDPState{
		work: 1, rows: 1,
		distinct: map[string]uint64{"a": 5, "b": 8},
		maxFrequency: map[string]uint64{"x": 2, "y": 3},
	}
	differentKeys := joinOrderDPState{
		work: 2, rows: 2,
		distinct: map[string]uint64{"a": 4, "c": 7},
		maxFrequency: map[string]uint64{"x": 3, "z": 4},
	}
	leftSummary := summarizeJoinOrderDPState(left)
	differentSummary := summarizeJoinOrderDPState(differentKeys)
	if leftSummary.distinctKeySum == differentSummary.distinctKeySum &&
		leftSummary.distinctKeyXOR == differentSummary.distinctKeyXOR {
		t.Fatal("fixture requires different distinct-key fingerprints")
	}
	if joinOrderDPStateDominatesSummarized(left, differentKeys, leftSummary, differentSummary) {
		t.Fatal("different statistic key sets must reject dominance")
	}

	// Force a synthetic fingerprint collision. Exact per-key checks must still
	// reject the incompatible domains rather than trusting the cached hashes.
	collidingSummary := differentSummary
	collidingSummary.distinctKeySum = leftSummary.distinctKeySum
	collidingSummary.distinctKeyXOR = leftSummary.distinctKeyXOR
	collidingSummary.maxFrequencyKeySum = leftSummary.maxFrequencyKeySum
	collidingSummary.maxFrequencyKeyXOR = leftSummary.maxFrequencyKeyXOR
	if joinOrderDPStateDominatesSummarized(left, differentKeys, leftSummary, collidingSummary) {
		t.Fatal("matching key fingerprints must not bypass exact map checks")
	}

	// Dominance requires the same statistic domains, so the accepted candidate
	// must expose exactly left's key sets with values that are no better than
	// left's on every metric (smaller NDV, larger maximum frequency).
	sameKeys := joinOrderDPState{
		work: 2, rows: 2,
		distinct: map[string]uint64{"a": 4, "b": 7},
		maxFrequency: map[string]uint64{"x": 2, "y": 4},
	}
	sameSummary := summarizeJoinOrderDPState(sameKeys)
	if !joinOrderDPStateDominatesSummarized(left, sameKeys, leftSummary, sameSummary) {
		t.Fatal("same statistic domains with dominating values should be accepted")
	}
}

var joinOrderParetoSummaryBenchmarkSink int

// BenchmarkJoinOrderParetoSummaryAmortization compares repeated measured
// dominance checks with summary construction plus summarized checks. The
// comparison workload grows with the candidate count and comparisons/state.
func BenchmarkJoinOrderParetoSummaryAmortization(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		input := makeFingerprintDensityBenchmarkStates(size, 16)
		states := make([]joinOrderDPState, 0, len(input))
		for _, state := range input {
			states = append(states, state)
		}
		for _, comparisonsPerState := range []int{1, 4, 16} {
			name := fmt.Sprintf("n=%d/comparisons_per_state=%d", size, comparisonsPerState)
			summaries := make([]joinOrderDPStateSummary, len(states))
			for i := range states {
				summaries[i] = summarizeJoinOrderDPState(states[i])
			}
			compare := func(measured bool, withBuild bool, b *testing.B) {
				b.ReportAllocs()
				sink := 0
				for iteration := 0; iteration < b.N; iteration++ {
					currentSummaries := summaries
					if withBuild {
						currentSummaries = make([]joinOrderDPStateSummary, len(states))
						for i := range states {
							currentSummaries[i] = summarizeJoinOrderDPState(states[i])
						}
					}
					count := 0
					for left := range states {
						for offset := 1; offset <= comparisonsPerState; offset++ {
							right := (left + offset) % len(states)
							if measured {
								if joinOrderDPStateDominatesMeasured(states[left], states[right], nil) {
									count++
								}
							} else if joinOrderDPStateDominatesSummarized(
								states[left], states[right], currentSummaries[left], currentSummaries[right],
							) {
								count++
							}
						}
					}
					sink += count
				}
				joinOrderParetoSummaryBenchmarkSink = sink
			}
			b.Run(name+"/measured", func(b *testing.B) {
				compare(true, false, b)
			})
			b.Run(name+"/summarized_with_build", func(b *testing.B) {
				compare(false, true, b)
			})
			b.Run(name+"/summarized_prebuilt", func(b *testing.B) {
				compare(false, false, b)
			})
		}
	}
}


func TestJoinOrderProductionBatchReusesOneSummaryPerCandidate(t *testing.T) {
	for _, size := range []int{
		joinOrderParetoPartitionThreshold,
		joinOrderParetoPartitionThreshold + 1,
		64,
		256,
	} {
		input := makeFingerprintDensityBenchmarkStates(size, 16)
		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)

		got := cloneJoinOrderParetoTestStates(input)
		stats := new(joinOrderParetoPruneStats)
		pruneJoinOrderDominatedStatesMeasured(got, stats)
		if actual, expected := joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want); !reflect.DeepEqual(actual, expected) {
			t.Fatalf("n=%d: production summarized frontier mismatch: got=%v want=%v", size, actual, expected)
		}
		wantSummaries := 0
		if size > joinOrderParetoPartitionThreshold {
			wantSummaries = size
		}
		if stats.SummaryBuilds != wantSummaries {
			t.Fatalf("n=%d: production built %d summaries, want %d", size, stats.SummaryBuilds, wantSummaries)
		}
		if size > joinOrderParetoPartitionThreshold && stats.SummaryHistogramBucketsCounted == 0 {
			t.Fatalf("n=%d: production summary path did not count histogram buckets", size)
		}
	}
}

func TestJoinOrderSummarizedBatchBuildsOneSummaryPerCandidate(t *testing.T) {
	for _, fixture := range []struct {
		size, groups int
	}{{joinOrderParetoPartitionThreshold + 1, 1}, {64, 16}, {256, 64}} {
		input := makeFingerprintDensityBenchmarkStates(fixture.size, fixture.groups)
		want := cloneJoinOrderParetoTestStates(input)
		pruneJoinOrderDominatedStatesPairwise(want, nil)

		got := cloneJoinOrderParetoTestStates(input)
		stats := new(joinOrderParetoPruneStats)
		pruneJoinOrderDominatedStatesSummarizedBatch(got, stats)
		if actual, expected := joinOrderParetoTestSignatures(got), joinOrderParetoTestSignatures(want); !reflect.DeepEqual(actual, expected) {
			t.Fatalf("n=%d groups=%d: summarized batch frontier mismatch: got=%v want=%v",
				fixture.size, fixture.groups, actual, expected)
		}
		if stats.SummaryBuilds != fixture.size {
			t.Fatalf("n=%d groups=%d: built %d summaries, want exactly one per candidate (%d)",
				fixture.size, fixture.groups, stats.SummaryBuilds, fixture.size)
		}
	}
}


func TestJoinOrderParetoGroupingAndSummaryFusionMatchesSeparatePasses(t *testing.T) {
	for _, fixture := range []struct { size, groups int }{
		{joinOrderParetoPartitionThreshold + 1, 1},
		{64, 16},
		{256, 64}, {512, 128}, {1024, 256},
	} {
		states := makeFingerprintDensityBenchmarkStates(fixture.size, fixture.groups)
		wantGroups := buildJoinOrderParetoCompatibilityGroups(states)
		stats := new(joinOrderParetoPruneStats)
		gotGroups, summaries := buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries(states, stats, true)
		if !reflect.DeepEqual(gotGroups.ordered, wantGroups.ordered) ||
			!reflect.DeepEqual(gotGroups.byKey, wantGroups.byKey) {
			t.Fatalf("n=%d groups=%d: fused grouping differs from standalone grouping", fixture.size, fixture.groups)
		}
		if len(summaries) != len(states) || stats.SummaryBuilds != len(states) {
			t.Fatalf("n=%d groups=%d: summaries=%d builds=%d candidates=%d",
				fixture.size, fixture.groups, len(summaries), stats.SummaryBuilds, len(states))
		}
		var expectedFingerprintEntries, expectedFingerprintBuckets int
		for key, state := range states {
			want := summarizeJoinOrderDPState(state)
			if got := summaries[key]; got != want {
				t.Fatalf("n=%d groups=%d key=%q: fused summary=%+v separate summary=%+v",
					fixture.size, fixture.groups, key, got, want)
			}
			buckets := 0
			for _, histogram := range state.valueFrequency { buckets += len(histogram) }
			expectedFingerprintEntries += len(state.distinct) + len(state.maxFrequency) + len(state.valueFrequency) + buckets
			expectedFingerprintBuckets += buckets
		}
		if stats.FingerprintEntries != expectedFingerprintEntries ||
			stats.FingerprintBuckets != expectedFingerprintBuckets {
			t.Fatalf("n=%d groups=%d: fingerprint counters entries=%d/%d buckets=%d/%d",
				fixture.size, fixture.groups, stats.FingerprintEntries, expectedFingerprintEntries,
				stats.FingerprintBuckets, expectedFingerprintBuckets)
		}
		if stats.SummaryHistogramMapsVisited != expectedFingerprintEntries-fingerprintTopLevelEntryCount(states)-expectedFingerprintBuckets {
			t.Fatalf("n=%d groups=%d: summary histogram map visits=%d",
				fixture.size, fixture.groups, stats.SummaryHistogramMapsVisited)
		}
	}
}


func TestJoinOrderHistogramFingerprintReusesBucketKeyHash(t *testing.T) {
	values := map[string]map[string]uint64{
		"region": {"east": 4, "west": 6},
		"channel": {"web": 3, "store": 7},
	}
	gotSum, gotXOR, gotMaps, gotBuckets, gotContentSum, gotContentXOR :=
		joinOrderNestedMapKeyFingerprintWithCounts(values)

	// Reference the pre-optimization composition: hash each bucket key once
	// for the key-set fingerprint, then hash it again inside the frequency
	// entry fingerprint. The optimized path must preserve these exact values.
	var wantSum, wantXOR, wantContentSum, wantContentXOR uint64
	wantMaps, wantBuckets := 0, 0
	for outerKey, buckets := range values {
		wantMaps++
		wantBuckets += len(buckets)
		var innerSum, innerXOR, valueSum, valueXOR uint64
		for value, frequency := range buckets {
			keyHash := joinOrderStringKeyFingerprint(value)
			innerSum += keyHash
			innerXOR ^= keyHash
			entry := joinOrderFrequencyEntryFingerprint(value, frequency)
			valueSum += entry
			valueXOR ^= entry
		}
		hash := joinOrderStringKeyFingerprint(outerKey)
		hash ^= innerSum + 0x517cc1b727220a95
		hash ^= innerXOR + uint64(len(buckets))*0x9e3779b97f4a7c15
		hash ^= hash >> 30
		hash *= 0xbf58476d1ce4e5b9
		hash ^= hash >> 27
		hash *= 0x94d049bb133111eb
		hash ^= hash >> 31
		wantSum += hash
		wantXOR ^= hash
		contentHash := hash ^ valueSum ^ (valueXOR + uint64(len(buckets))*0x94d049bb133111eb)
		contentHash ^= contentHash >> 30
		contentHash *= 0xbf58476d1ce4e5b9
		contentHash ^= contentHash >> 27
		contentHash *= 0x94d049bb133111eb
		contentHash ^= contentHash >> 31
		wantContentSum += contentHash
		wantContentXOR ^= contentHash
	}
	if gotSum != wantSum || gotXOR != wantXOR ||
		gotMaps != wantMaps || gotBuckets != wantBuckets ||
		gotContentSum != wantContentSum || gotContentXOR != wantContentXOR {
		t.Fatalf("optimized histogram fingerprints differ from reference: got=(%d,%d,%d,%d,%d,%d) want=(%d,%d,%d,%d,%d,%d)",
			gotSum, gotXOR, gotMaps, gotBuckets, gotContentSum, gotContentXOR,
			wantSum, wantXOR, wantMaps, wantBuckets, wantContentSum, wantContentXOR)
	}
}


func joinOrderNestedMapKeyFingerprintLegacy(values map[string]map[string]uint64) (sum, xor, contentSum, contentXOR uint64) {
	for outerKey, buckets := range values {
		innerSum, innerXOR := uint64(0), uint64(0)
		valueSum, valueXOR := uint64(0), uint64(0)
		for value, frequency := range buckets {
			keyHash := joinOrderStringKeyFingerprint(value)
			innerSum += keyHash
			innerXOR ^= keyHash
			entry := joinOrderFrequencyEntryFingerprint(value, frequency)
			valueSum += entry
			valueXOR ^= entry
		}
		hash := joinOrderStringKeyFingerprint(outerKey)
		hash ^= innerSum + 0x517cc1b727220a95
		hash ^= innerXOR + uint64(len(buckets))*0x9e3779b97f4a7c15
		hash ^= hash >> 30
		hash *= 0xbf58476d1ce4e5b9
		hash ^= hash >> 27
		hash *= 0x94d049bb133111eb
		hash ^= hash >> 31
		contentHash := hash ^ valueSum ^ (valueXOR + uint64(len(buckets))*0x94d049bb133111eb)
		contentHash ^= contentHash >> 30
		contentHash *= 0xbf58476d1ce4e5b9
		contentHash ^= contentHash >> 27
		contentHash *= 0x94d049bb133111eb
		contentHash ^= contentHash >> 31
		sum += hash
		xor ^= hash
		contentSum += contentHash
		contentXOR ^= contentHash
	}
	return sum, xor, contentSum, contentXOR
}

// BenchmarkJoinOrderHistogramFingerprintKeyHashReuse compares the optimized
// single-hash-per-bucket path with the former repeated bucket-key hashing.
func BenchmarkJoinOrderHistogramFingerprintKeyHashReuse(b *testing.B) {
	states := makeFingerprintDensityBenchmarkStates(256, 16)
	var histograms []map[string]map[string]uint64
	for _, state := range states {
		if len(state.valueFrequency) != 0 {
			histograms = append(histograms, state.valueFrequency)
		}
	}
	b.Run("reused_key_hash", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		for i := 0; i < b.N; i++ {
			for _, histogram := range histograms {
				sum, xor, _, _, contentSum, contentXOR := joinOrderNestedMapKeyFingerprintWithCounts(histogram)
				sink += sum ^ xor ^ contentSum ^ contentXOR
			}
		}
		joinOrderParetoSummaryBenchmarkSink = int(sink)
	})
	b.Run("legacy_rehash", func(b *testing.B) {
		b.ReportAllocs()
		var sink uint64
		for i := 0; i < b.N; i++ {
			for _, histogram := range histograms {
				sum, xor, contentSum, contentXOR := joinOrderNestedMapKeyFingerprintLegacy(histogram)
				sink += sum ^ xor ^ contentSum ^ contentXOR
			}
		}
		joinOrderParetoSummaryBenchmarkSink = int(sink)
	})
}

func fingerprintTopLevelEntryCount(states map[string]joinOrderDPState) int {
	total := 0
	for _, state := range states { total += len(state.distinct) + len(state.maxFrequency) }
	return total
}


// BenchmarkJoinOrderParetoFusedGroupingAndSummary compares the fused
// candidate-map traversal with the former two-pass composition.
func BenchmarkJoinOrderParetoFusedGroupingAndSummary(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		states := makeFingerprintDensityBenchmarkStates(size, 16)
		b.Run(fmt.Sprintf("n=%d/fused", size), func(b *testing.B) {
			b.ReportAllocs()
			sink := 0
			for i := 0; i < b.N; i++ {
				groups, summaries := buildJoinOrderParetoCompatibilityGroupsMeasuredWithSummaries(states, nil, true)
				sink += len(groups.byKey) + len(summaries)
			}
			joinOrderParetoSummaryBenchmarkSink = sink
		})
		b.Run(fmt.Sprintf("n=%d/two_pass", size), func(b *testing.B) {
			b.ReportAllocs()
			sink := 0
			for i := 0; i < b.N; i++ {
				groups := buildJoinOrderParetoCompatibilityGroups(states)
				summaries := make(map[string]joinOrderDPStateSummary, len(states))
				for key, state := range states { summaries[key] = summarizeJoinOrderDPState(state) }
				sink += len(groups.byKey) + len(summaries)
			}
			joinOrderParetoSummaryBenchmarkSink = sink
		})
	}
}


// TestJoinOrderNestedHistogramFingerprintOrderIndependenceAndFrequencySensitivity
// verifies that nested map insertion order does not affect fingerprints, while
// frequency changes affect only the content fingerprint and not the key-set
// fingerprint used for compatibility partitioning.
func TestJoinOrderNestedHistogramFingerprintOrderIndependenceAndFrequencySensitivity(t *testing.T) {
	first := map[string]map[string]uint64{
		"region": {"east": 4, "west": 6},
		"channel": {"web": 3, "store": 7},
	}
	reordered := make(map[string]map[string]uint64)
	reordered["channel"] = map[string]uint64{"store": 7, "web": 3}
	reordered["region"] = map[string]uint64{"west": 6, "east": 4}

	fingerprint := func(values map[string]map[string]uint64) [6]uint64 {
		sum, xor, maps, buckets, contentSum, contentXOR := joinOrderNestedMapKeyFingerprintWithCounts(values)
		return [6]uint64{sum, xor, uint64(maps), uint64(buckets), contentSum, contentXOR}
	}
	want := fingerprint(first)
	if got := fingerprint(reordered); got != want {
		t.Fatalf("fingerprint depends on map insertion order: got=%v want=%v", got, want)
	}

	changedFrequency := map[string]map[string]uint64{
		"region": {"east": 5, "west": 5},
		"channel": {"web": 3, "store": 7},
	}
	got := fingerprint(changedFrequency)
	if got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("frequency change altered key-set fingerprint: got=%v want=%v", got[:2], want[:2])
	}
	if got[4] == want[4] && got[5] == want[5] {
		t.Fatalf("frequency change did not alter content fingerprint: got=%v", got[4:])
	}

	changedDomain := map[string]map[string]uint64{
		"region": {"north": 4, "south": 6},
		"channel": {"web": 3, "store": 7},
	}
	domain := fingerprint(changedDomain)
	if domain[0] == want[0] && domain[1] == want[1] {
		t.Fatalf("key-domain change unexpectedly retained both key-set fingerprints: got=%v", domain[:2])
	}
}

// BenchmarkJoinOrderHistogramFingerprintScale measures nested histogram
// fingerprint cost across increasing candidate populations. Fixture creation
// stays outside the timed loop so the benchmark isolates fingerprint work.
func BenchmarkJoinOrderHistogramFingerprintScale(b *testing.B) {
	for _, size := range []int{64, 256, 1024} {
		states := makeFingerprintDensityBenchmarkStates(size, 16)
		histograms := make([]map[string]map[string]uint64, 0, len(states))
		for _, state := range states {
			if len(state.valueFrequency) != 0 {
				histograms = append(histograms, state.valueFrequency)
			}
		}
		b.Run(fmt.Sprintf("candidates=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			var sink uint64
			for i := 0; i < b.N; i++ {
				for _, histogram := range histograms {
					sum, xor, maps, buckets, contentSum, contentXOR :=
						joinOrderNestedMapKeyFingerprintWithCounts(histogram)
					sink += sum ^ xor ^ uint64(maps) ^ uint64(buckets) ^ contentSum ^ contentXOR
				}
			}
			joinOrderParetoSummaryBenchmarkSink = int(sink)
		})
	}
}


// TestJoinOrderNestedHistogramFingerprintMatchesLegacyAcrossGeneratedMaps
// differentially checks the optimized hash-reuse implementation against the
// pre-optimization composition over deterministic sparse and dense maps.
func TestJoinOrderNestedHistogramFingerprintMatchesLegacyAcrossGeneratedMaps(t *testing.T) {
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 {
		seed ^= seed << 7
		seed ^= seed >> 9
		seed ^= seed << 8
		return seed
	}

	for fixture := 0; fixture < 512; fixture++ {
		values := make(map[string]map[string]uint64)
		outerCount := int(next() % 12)
		for outer := 0; outer < outerCount; outer++ {
			buckets := make(map[string]uint64)
			bucketCount := int(next() % 24)
			for bucket := 0; bucket < bucketCount; bucket++ {
				// Include repeated logical keys to exercise overwrite behavior,
				// empty maps, zero frequencies, and a wide range of counts.
				key := fmt.Sprintf("value-%d", next()%32)
				buckets[key] = next()
			}
			values[fmt.Sprintf("histogram-%d", next()%16)] = buckets
		}

		gotSum, gotXOR, gotMaps, gotBuckets, gotContentSum, gotContentXOR :=
			joinOrderNestedMapKeyFingerprintWithCounts(values)
		wantSum, wantXOR, wantContentSum, wantContentXOR :=
			joinOrderNestedMapKeyFingerprintLegacy(values)
		wantMaps, wantBuckets := 0, 0
		for _, buckets := range values {
			wantMaps++
			wantBuckets += len(buckets)
		}
		if gotSum != wantSum || gotXOR != wantXOR ||
			gotMaps != wantMaps || gotBuckets != wantBuckets ||
			gotContentSum != wantContentSum || gotContentXOR != wantContentXOR {
			t.Fatalf("fixture %d mismatch: got=(%d,%d,%d,%d,%d,%d) want=(%d,%d,%d,%d,%d,%d)",
				fixture, gotSum, gotXOR, gotMaps, gotBuckets, gotContentSum, gotContentXOR,
				wantSum, wantXOR, wantMaps, wantBuckets, wantContentSum, wantContentXOR)
		}
	}
}


// BenchmarkJoinOrderParetoFlatPruneLargeFrontiers measures the complete
// flat-partitioned Pareto pruning pass at larger candidate populations.
// The state fixtures are immutable and shared; only the candidate map is
// copied per iteration because pruning deletes dominated entries from it.
func BenchmarkJoinOrderParetoFlatPruneLargeFrontiers(b *testing.B) {
	for _, size := range []int{1024, 4096, 8192} {
		fixture := makeFingerprintDensityBenchmarkStates(size, 16)
		b.Run(fmt.Sprintf("candidates=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var retained int
			for i := 0; i < b.N; i++ {
				states := make(map[string]joinOrderDPState, len(fixture))
				for key, state := range fixture {
					states[key] = state
				}
				pruneJoinOrderDominatedStatesFlatPartitioned(states, nil)
				retained += len(states)
			}
			joinOrderParetoSummaryBenchmarkSink = retained
		})
	}
}


func FuzzJoinOrderParetoSummarizedDominanceMatchesExact(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{255, 128, 64, 32, 16, 8, 4, 2, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 512 {
			data = data[:512]
		}
		buildState := func(offset int) joinOrderDPState {
			state := joinOrderDPState{
				rows: uint64(len(data)) + 1,
				work: uint64(offset + 1),
				feedbackApplied: offset%2 == 0,
				heuristic: offset%3 == 0,
				confidenceLineage: uint16(offset * 17),
				evidenceLineage: uint64(offset) * 0x102030405,
				coverageLineage: string([]byte{byte(offset), byte(len(data))}),
				distinct: make(map[string]uint64),
				maxFrequency: make(map[string]uint64),
				valueFrequency: make(map[string]map[string]uint64),
			}
			for i, value := range data {
				keyIndex := int(value) % 16
				key := string([]byte{byte('a' + keyIndex)})
				if (i+offset)%3 != 0 {
					state.distinct[key] = uint64(value) + uint64(offset)
				}
				if (i+offset)%4 != 0 {
					state.maxFrequency[key] = uint64(value) + uint64(offset)
				}
				if (i+offset)%5 != 0 {
					outer := string([]byte{byte('A' + (keyIndex % 4))})
					buckets := state.valueFrequency[outer]
					if buckets == nil {
						buckets = make(map[string]uint64)
						state.valueFrequency[outer] = buckets
					}
					bucket := string([]byte{byte('k' + (i % 8))})
					buckets[bucket] = uint64(value) + uint64(i) + uint64(offset)
				}
			}
			return state
		}

		left := buildState(0)
		right := buildState(1)
		leftSummary := summarizeJoinOrderDPState(left)
		rightSummary := summarizeJoinOrderDPState(right)
		exact := joinOrderDPStateDominatesMeasured(left, right, nil)
		summarized := joinOrderDPStateDominatesSummarized(left, right, leftSummary, rightSummary)
		if exact != summarized {
			t.Fatalf("summary dominance mismatch: exact=%v summarized=%v left=%+v right=%+v leftSummary=%+v rightSummary=%+v",
				exact, summarized, left, right, leftSummary, rightSummary)
		}

		// Reverse direction is intentionally checked too: dominance is
		// directional, and map fingerprints must reject incompatible domains
		// symmetrically without becoming a substitute for exact checks.
		exact = joinOrderDPStateDominatesMeasured(right, left, nil)
		summarized = joinOrderDPStateDominatesSummarized(right, left, rightSummary, leftSummary)
		if exact != summarized {
			t.Fatalf("reverse summary dominance mismatch: exact=%v summarized=%v", exact, summarized)
		}
	})
}

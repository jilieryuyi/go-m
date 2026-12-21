package runtime

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

func TestJoinOrderFrontierCardinalityReserveProtectsCheaperContinuation(t *testing.T) {
	const limit = 4
	const nextBuildRows = uint64(100)
	candidates := make([]joinOrderDPRankedState, 40)
	for i := range candidates {
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: uint64(i + 1),
				rows: 1000,
				order: []int{i % 8, (i + 1) % 8},
			},
			signature: string(rune('a' + i)),
		}
	}
	// This prefix has a higher sunk cost, so ordinary Top-K drops it. Its
	// cardinality is sufficiently smaller that every continuation is cheaper.
	candidates[39].state.work = 100
	candidates[39].state.rows = 1
	candidates[39].signature = "low-cardinality"

	source := joinOrderFrontierCandidateSource{ranked: candidates}
	workOnly := retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, false, nil)
	if _, retained := workOnly["low-cardinality"]; retained {
		t.Fatal("fixture error: ordinary work-ranked Top-K unexpectedly retained low-cardinality path")
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, limit, false, nil)
	reserved, ok := got["low-cardinality"]
	if !ok {
		t.Fatal("cardinality-aware frontier dropped the low-cardinality continuation")
	}
	if !reserved.heuristic {
		t.Fatal("reserved candidate must be marked heuristic after frontier pruning")
	}

	continuationWork := func(state joinOrderDPState) uint64 {
		return state.work + state.rows*nextBuildRows
	}
	bestOrdinary := ^uint64(0)
	for _, state := range workOnly {
		if cost := continuationWork(state); cost < bestOrdinary {
			bestOrdinary = cost
		}
	}
	if gotCost := continuationWork(reserved); gotCost >= bestOrdinary {
		t.Fatalf("reserved continuation cost=%d, ordinary frontier best=%d; expected cardinality reserve to preserve the cheaper future path", gotCost, bestOrdinary)
	}
}

func TestJoinOrderFrontierCardinalityReservePreservesFeedbackBaseline(t *testing.T) {
	// Baseline reservation makes every non-feedback state ineligible for
	// eviction, so each reservation needs its own feedback-applied victim.
	// This fixture therefore supplies two expendable feedback lineages on top
	// of the confidence winner, the reserved baseline, and one ordinary state.
	const limit = 5
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 100, rows: 1, feedbackApplied: true, order: []int{0}}, signature: "feedback-small"},
		{state: joinOrderDPState{work: 1, rows: 100, feedbackApplied: true, order: []int{1}}, signature: "feedback-next"},
		{state: joinOrderDPState{work: 20, rows: 400, feedbackApplied: true, order: []int{2}}, signature: "feedback-evictable"},
		{state: joinOrderDPState{work: 25, rows: 450, feedbackApplied: true, order: []int{3}}, signature: "feedback-evictable-2"},
		{state: joinOrderDPState{work: 2, rows: 50, order: []int{4}}, signature: "baseline"},
		{state: joinOrderDPState{work: 30, rows: 500, order: []int{5}}, signature: "ordinary"},
		{state: joinOrderDPState{work: 90, rows: 900, distinct: map[string]uint64{"future-key": 800}, order: []int{6}}, signature: "high-ndv"},
	}
	source := joinOrderFrontierCandidateSource{ranked: candidates}
	if _, retained := retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, true, nil)["high-ndv"]; retained {
		t.Fatal("fixture error: work-ranked baseline reservation unexpectedly retained the high-NDV path")
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, limit, true, nil)
	if _, ok := got["baseline"]; !ok {
		t.Fatal("cardinality reservation displaced the non-feedback baseline")
	}
	if _, ok := got["feedback-small"]; !ok {
		t.Fatal("cardinality reservation did not preserve the smallest-row continuation")
	}
	if _, ok := got["high-ndv"]; !ok {
		t.Fatal("high-NDV reservation displaced by the feedback baseline")
	}
	if _, ok := got["ordinary"]; !ok {
		t.Fatal("baseline reservation must not spend a non-feedback slot on a reservation")
	}
	if len(got) != limit {
		t.Fatalf("frontier size=%d, want %d", len(got), limit)
	}
}


func TestJoinOrderFrontierPreservesHighNDVContinuation(t *testing.T) {
	const frontierLimit = 128
	const relationRows = uint64(100000)
	candidates := make([]joinOrderDPRankedState, frontierLimit+1)
	for i := range candidates {
		ndv := uint64(i + 1)
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: uint64(i + 1),
				rows: relationRows,
				distinct: map[string]uint64{"future-join-key": ndv},
				order: []int{i},
			},
			signature: fmt.Sprintf("candidate-%03d", i),
		}
	}
	// The last state has the highest NDV but is ranked 129th by sunk work.
	// All 129 states are Pareto-incomparable: work improves in one direction,
	// while the future join-key NDV improves in the other.
	candidates[frontierLimit].state.distinct["future-join-key"] = relationRows
	states := make(map[string]joinOrderDPState, len(candidates))
	for _, candidate := range candidates {
		states[candidate.signature] = candidate.state
	}
	pruneJoinOrderDominatedStates(states)
	if len(states) != frontierLimit+1 {
		t.Fatalf("Pareto pass retained %d states, want %d incomparable states", len(states), frontierLimit+1)
	}

	source := joinOrderFrontierCandidateSource{ranked: candidates}
	withoutNDVReserve := retainJoinOrderDPFrontierGeneratedWithStableRank(source, frontierLimit, false, nil)
	if _, ok := withoutNDVReserve[candidates[frontierLimit].signature]; ok {
		t.Fatal("fixture error: work-only Top-K unexpectedly retained the high-NDV path")
	}
	if _, ok := withoutNDVReserve[candidates[0].signature]; !ok {
		t.Fatal("fixture error: minimum-row reserve candidate should already be in work-only Top-K")
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, frontierLimit, false, nil)
	highNDV, ok := got[candidates[frontierLimit].signature]
	if !ok {
		t.Fatal("frontier dropped the high-NDV path needed by a later equality join")
	}
	if !highNDV.heuristic {
		t.Fatal("high-NDV reserve must be marked heuristic after frontier pruning")
	}

	rightRows := relationRows
	rightNDV := uint64(100)
	continuationWork := func(state joinOrderDPState) uint64 {
		estimate, err := EstimateJoinCardinality(JoinCardinalityInput{
			Kind: JoinKindInner, LeftRows: state.rows, RightRows: rightRows,
			LeftDistinctKeys: state.distinct["future-join-key"], RightDistinctKeys: rightNDV,
		})
		if err != nil {
			t.Fatalf("estimate continuation: %v", err)
		}
		return saturatingAdd(state.work, saturatingAdd(saturatingMul(state.rows, rightRows), estimate.Rows))
	}
	bestRetained := ^uint64(0)
	for _, state := range withoutNDVReserve {
		if cost := continuationWork(state); cost < bestRetained {
			bestRetained = cost
		}
	}
	if cost := continuationWork(highNDV); cost >= bestRetained {
		t.Fatalf("high-NDV continuation cost=%d, work-only frontier best=%d; expected reserve to retain the cheaper future path", cost, bestRetained)
	}
}

func TestJoinOrderFrontierReservesNDVIndependentlyForEachFutureKey(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 1, rows: 1, order: []int{0}}, signature: "small-row"},
		{state: joinOrderDPState{work: 2, rows: 100, distinct: map[string]uint64{"key-a": 10}, order: []int{1}}, signature: "ordinary-a"},
		{state: joinOrderDPState{work: 3, rows: 100, distinct: map[string]uint64{"key-b": 10}, order: []int{2}}, signature: "ordinary-b"},
		{state: joinOrderDPState{work: 4, rows: 100, distinct: map[string]uint64{"key-a": 90, "unrelated-key": 1000}, order: []int{3}}, signature: "key-a-continuation"},
		{state: joinOrderDPState{work: 5, rows: 100, distinct: map[string]uint64{"key-b": 80}, order: []int{4}}, signature: "key-b-continuation"},
	}
	const limit = 3
	source := joinOrderFrontierCandidateSource{ranked: candidates}
	workOnly := retainJoinOrderDPFrontierGeneratedWithStableRank(source, limit, false, nil)
	for _, signature := range []string{"key-a-continuation", "key-b-continuation"} {
		if _, exists := workOnly[signature]; exists {
			t.Fatalf("fixture error: work-only Top-K unexpectedly retained %q", signature)
		}
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, limit, false, nil)
	for _, signature := range []string{"small-row", "key-a-continuation", "key-b-continuation"} {
		state, exists := got[signature]
		if !exists {
			t.Fatalf("frontier dropped independent continuation %q: %#v", signature, got)
		}
		if signature != "small-row" && !state.heuristic {
			t.Fatalf("reserved continuation %q must be marked heuristic", signature)
		}
	}
	if len(got) != limit {
		t.Fatalf("frontier size=%d, want %d", len(got), limit)
	}
}

func TestJoinOrderFrontierPerKeyNDVTieUsesStableWorkRank(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 1, rows: 1, order: []int{0}}, signature: "small"},
		{state: joinOrderDPState{work: 2, rows: 2, order: []int{1}}, signature: "ordinary"},
		{state: joinOrderDPState{work: 3, rows: 100, distinct: map[string]uint64{"future-key": 40}, order: []int{2}}, signature: "lower-work-tie"},
		{state: joinOrderDPState{work: 4, rows: 100, distinct: map[string]uint64{"future-key": 40}, order: []int{3}}, signature: "higher-work-tie"},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 2, false, nil)
	if _, ok := got["lower-work-tie"]; !ok {
		t.Fatalf("equal-NDV candidates must use stable work rank: %#v", got)
	}
	if _, ok := got["higher-work-tie"]; ok {
		t.Fatalf("higher-work equal-NDV candidate should not displace the stable winner: %#v", got)
	}
	if _, ok := got["small"]; !ok {
		t.Fatalf("minimum-row candidate must remain reserved: %#v", got)
	}
}

func TestJoinOrderFrontierCapacityPrefersBestContinuationAcrossKeys(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 1, rows: 1, order: []int{0}}, signature: "small-row"},
		{state: joinOrderDPState{work: 5, rows: 100, distinct: map[string]uint64{"z-key": 80}, order: []int{1}}, signature: "best-continuation"},
		{state: joinOrderDPState{work: 50, rows: 100, distinct: map[string]uint64{"a-key": 90}, order: []int{2}}, signature: "lexically-first-but-costlier"},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 2, false, nil)
	if _, ok := got["best-continuation"]; !ok {
		t.Fatalf("capacity should be allocated by candidate rank, not key spelling: %#v", got)
	}
	if _, ok := got["lexically-first-but-costlier"]; ok {
		t.Fatalf("lexically earlier key must not displace a better continuation: %#v", got)
	}
	if _, ok := got["small-row"]; !ok {
		t.Fatalf("minimum-row continuation must remain protected: %#v", got)
	}
}


func TestJoinOrderFrontierCardinalityReserveGrowsKeyIndexForLaterCandidates(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 1, rows: 1000, order: []int{0}}, signature: "no-statistics"},
		{state: joinOrderDPState{
			work: 30,
			rows: 2000,
			distinct: map[string]uint64{"late-key": 90},
			maxFrequency: map[string]uint64{"late-key": 2},
			order: []int{1},
		}, signature: "late-key-continuation"},
		{state: joinOrderDPState{work: 20, rows: 3000, order: []int{2}}, signature: "ordinary"},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 2, false, nil,
	)
	if _, ok := got["late-key-continuation"]; !ok {
		t.Fatalf("first-candidate capacity hint must not prevent indexing later keys: %#v", got)
	}
}


var joinOrderCardinalityKeyShapeBenchmarkSink map[string]joinOrderDPState

func BenchmarkJoinOrderFrontierCardinalityReserveKeyShapes(b *testing.B) {
	makeCandidates := func(candidateCount, keyCount int, heterogeneous bool) []joinOrderDPRankedState {
		candidates := make([]joinOrderDPRankedState, candidateCount)
		for i := range candidates {
			distinct := make(map[string]uint64, keyCount)
			maxFrequency := make(map[string]uint64, keyCount)
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("shared-key-%02d", keyIndex)
				if heterogeneous {
					key = fmt.Sprintf("candidate-%03d-key-%02d", i, keyIndex)
				}
				distinct[key] = uint64(100 + i + keyIndex)
				maxFrequency[key] = uint64(2 + keyIndex)
			}
			candidates[i] = joinOrderDPRankedState{
				state: joinOrderDPState{
					work: uint64(i + 1),
					rows: uint64(1000 + i),
					distinct: distinct,
					maxFrequency: maxFrequency,
					order: []int{i},
				},
				signature: fmt.Sprintf("candidate-signature-%03d", i),
			}
		}
		return candidates
	}
	for _, shape := range []struct {
		name string
		heterogeneous bool
	}{
		{name: "stable_keys"},
		{name: "heterogeneous_keys", heterogeneous: true},
	} {
		b.Run(shape.name, func(b *testing.B) {
			candidates := makeCandidates(128, 8, shape.heterogeneous)
			source := joinOrderFrontierCandidateSource{ranked: candidates}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderCardinalityKeyShapeBenchmarkSink = retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					source, 48, false, nil,
				)
			}
		})
	}
}


func TestJoinOrderFrontierCombinedSignalCollectionKeepsIndependentNDVAndSkewWinners(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{
			state: joinOrderDPState{
				work: 1, rows: 1000,
				distinct: map[string]uint64{"shared-key": 100},
				maxFrequency: map[string]uint64{"shared-key": 90},
				order: []int{0},
			},
			signature: "highest-ndv",
		},
		{
			state: joinOrderDPState{
				work: 2, rows: 10,
				distinct: map[string]uint64{"shared-key": 10},
				maxFrequency: map[string]uint64{"shared-key": 9},
				order: []int{1},
			},
			signature: "smallest-rows",
		},
		{
			state: joinOrderDPState{
				work: 3, rows: 500,
				distinct: map[string]uint64{"shared-key": 20},
				maxFrequency: map[string]uint64{"shared-key": 18},
				order: []int{2},
			},
			signature: "ordinary-top-k",
		},
		{
			state: joinOrderDPState{
				work: 100, rows: 1000,
				distinct: map[string]uint64{"shared-key": 50},
				maxFrequency: map[string]uint64{"shared-key": 1},
				order: []int{3},
			},
			signature: "least-skew",
		},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 3, false, nil,
	)
	for _, signature := range []string{"highest-ndv", "smallest-rows", "least-skew"} {
		if _, exists := got[signature]; !exists {
			t.Fatalf("combined per-key collection dropped independent winner %q: %#v", signature, got)
		}
	}
	if _, exists := got["ordinary-top-k"]; exists {
		t.Fatalf("ordinary Top-K candidate should yield its slot to the least-skew continuation: %#v", got)
	}
}


func TestJoinOrderFrontierContinuationSignatureDedupAcrossKeys(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{
			state: joinOrderDPState{work: 1, rows: 1, order: []int{0}},
			signature: "small-row",
		},
		{
			state: joinOrderDPState{
				work: 2, rows: 100,
				distinct: map[string]uint64{"key-a": 10, "key-b": 10},
				maxFrequency: map[string]uint64{"key-a": 9, "key-b": 9},
				order: []int{1},
			},
			signature: "ordinary",
		},
		{
			state: joinOrderDPState{
				work: 100, rows: 1000,
				distinct: map[string]uint64{"key-a": 90, "key-b": 80},
				maxFrequency: map[string]uint64{"key-a": 1, "key-b": 1},
				order: []int{2},
			},
			signature: "multi-key-winner",
		},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 2, false, nil,
	)
	if len(got) != 2 {
		t.Fatalf("frontier size=%d, want 2: %#v", len(got), got)
	}
	if _, exists := got["multi-key-winner"]; !exists {
		t.Fatalf("multi-key NDV/skew winner was not retained: %#v", got)
	}
	if _, exists := got["small-row"]; !exists {
		t.Fatalf("small-row baseline should remain retained: %#v", got)
	}
}


func TestJoinOrderFrontierReservationCachesSelectedStateSignatures(t *testing.T) {
	candidates := []joinOrderDPState{
		{work: 1, rows: 1, order: []int{0}},
		{
			work: 100, rows: 1000, order: []int{1},
			distinct: map[string]uint64{"a": 90, "b": 80, "c": 70, "d": 60},
			maxFrequency: map[string]uint64{"a": 1, "b": 1, "c": 1, "d": 1},
		},
	}
	workspace := new(joinOrderSignatureWorkspace)
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: candidates, workspace: workspace},
		2, false, nil,
	)
	winnerSignature := joinOrderStateSignature(candidates[1])
	if _, exists := got[winnerSignature]; !exists {
		t.Fatalf("multi-key winner signature %q was not retained: %#v", winnerSignature, got)
	}
	if _, exists := got[joinOrderStateSignature(candidates[0])]; !exists {
		t.Fatalf("small-row baseline was not retained: %#v", got)
	}
}

var joinOrderFrontierReservationSignatureBenchmarkSink map[string]joinOrderDPState

func BenchmarkJoinOrderFrontierReservationSelectedSignatures(b *testing.B) {
	for _, keyCount := range []int{4, 16, 64, 256} {
		candidates := make([]joinOrderDPState, 128)
		for i := range candidates {
			state := joinOrderDPState{
				work: uint64(i + 1), rows: uint64(1000 + i), order: []int{i},
				distinct: make(map[string]uint64, keyCount),
				maxFrequency: make(map[string]uint64, keyCount),
			}
			for key := 0; key < keyCount; key++ {
				name := fmt.Sprintf("key-%03d", key)
				state.distinct[name] = uint64(i + key + 1)
				state.maxFrequency[name] = uint64(i + 1)
			}
			candidates[i] = state
		}
		b.Run(fmt.Sprintf("keys=%d", keyCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				workspace := new(joinOrderSignatureWorkspace)
				joinOrderFrontierReservationSignatureBenchmarkSink =
					retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{states: candidates, workspace: workspace},
						16, false, nil,
					)
			}
		})
	}
}


var joinOrderFrontierSortBenchmarkSink []joinOrderDPRankedState

func BenchmarkJoinOrderFrontierContinuationSort(b *testing.B) {
	for _, count := range []int{128, 512, 1024, 2048, 8192} {
		base := make([]joinOrderDPRankedState, count)
		for i := range base {
			base[i] = joinOrderDPRankedState{
				state: joinOrderDPState{work: uint64((i * 7919) % 4093), order: []int{i % 31, (i * 7) % 31}},
				signature: fmt.Sprintf("candidate-%04d", i),
			}
		}
		compare := func(left, right joinOrderDPRankedState) int {
			if left.state.work < right.state.work {
				return -1
			}
			if left.state.work > right.state.work {
				return 1
			}
			if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
				return order
			}
			return strings.Compare(left.signature, right.signature)
		}
		less := func(left, right joinOrderDPRankedState) bool {
			return compare(left, right) < 0
		}
		b.Run(fmt.Sprintf("n=%d/sort.Slice", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				items := append([]joinOrderDPRankedState(nil), base...)
				sort.Slice(items, func(i, j int) bool { return less(items[i], items[j]) })
				joinOrderFrontierSortBenchmarkSink = items
			}
		})
		b.Run(fmt.Sprintf("n=%d/slices.SortFunc", count), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				items := append([]joinOrderDPRankedState(nil), base...)
				slices.SortFunc(items, compare)
				joinOrderFrontierSortBenchmarkSink = items
			}
		})
	}
}

// BenchmarkJoinOrderFrontierCardinalityReserveCandidateScaling measures how
// reservation cost grows with candidate count independently from key density.
// Keep key names shared so each candidate competes in the same per-key winner
// sets; this complements the heterogeneous-key benchmark above.
func BenchmarkJoinOrderFrontierCardinalityReserveCandidateScaling(b *testing.B) {
	for _, candidateCount := range []int{128, 512, 2048} {
		for _, keyCount := range []int{4, 16, 64} {
			b.Run(fmt.Sprintf("candidates=%d/keys=%d", candidateCount, keyCount), func(b *testing.B) {
				candidates := make([]joinOrderDPRankedState, candidateCount)
				for i := range candidates {
					distinct := make(map[string]uint64, keyCount)
					maxFrequency := make(map[string]uint64, keyCount)
					for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
						key := fmt.Sprintf("shared-key-%03d", keyIndex)
						distinct[key] = uint64(1 + (i*17+keyIndex*31)%(10000+i+1))
						maxFrequency[key] = uint64(1 + (i*13+keyIndex*19)%(1000+i+1))
					}
					state := joinOrderDPState{
						work: uint64(i + 1),
						rows: uint64(10000 + i),
						order: []int{i % 97, (i * 7) % 97},
						distinct: distinct,
						maxFrequency: maxFrequency,
					}
					candidates[i] = joinOrderDPRankedState{
						state: state,
						signature: fmt.Sprintf("scale-%05d", i),
					}
				}
				source := joinOrderFrontierCandidateSource{ranked: candidates}
				b.ReportAllocs()
				b.SetBytes(int64(candidateCount * keyCount))
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					joinOrderCardinalityKeyShapeBenchmarkSink =
						retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, 48, false, nil,
						)
				}
			})
		}
	}
}


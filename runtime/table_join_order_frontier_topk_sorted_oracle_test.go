package runtime

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func joinOrderFrontierRetentionSortedOracle(
	candidates []joinOrderDPRankedState,
	limit int,
	reserveBaseline bool,
	stableRank []int,
) map[string]joinOrderDPState {
	if limit <= 0 {
		return map[string]joinOrderDPState{}
	}
	bestBySignature := make(map[string]joinOrderDPRankedState, len(candidates))
	var baseline joinOrderDPRankedState
	hasBaseline := false
	for _, candidate := range candidates {
		if current, exists := bestBySignature[candidate.signature]; !exists ||
			compareJoinOrderDPRankedState(candidate, current, stableRank) < 0 {
			bestBySignature[candidate.signature] = candidate
		}
		if reserveBaseline && !candidate.state.feedbackApplied &&
			(!hasBaseline || compareJoinOrderDPRankedState(candidate, baseline, stableRank) < 0) {
			baseline, hasBaseline = candidate, true
		}
	}
	unique := make([]joinOrderDPRankedState, 0, len(bestBySignature))
	for _, candidate := range bestBySignature {
		unique = append(unique, candidate)
	}
	sort.Slice(unique, func(i, j int) bool {
		return compareJoinOrderDPRankedState(unique[i], unique[j], stableRank) < 0
	})
	pruned := len(unique) > limit
	if len(unique) > limit {
		unique = unique[:limit]
	}
	if hasBaseline {
		found := false
		for _, candidate := range unique {
			if candidate.signature == baseline.signature {
				found = true
				break
			}
		}
		if !found && len(unique) > 0 {
			unique[len(unique)-1] = bestBySignature[baseline.signature]
		}
	}
	kept := make(map[string]joinOrderDPState, len(unique))
	for _, candidate := range unique {
		state := candidate.state
		if pruned {
			state.heuristic = true
		}
		kept[candidate.signature] = state
	}
	return kept
}

func joinOrderFrontierRetentionOracleFixture(count int) []joinOrderDPRankedState {
	candidates := make([]joinOrderDPRankedState, 0, count+count/3)
	for index := 0; index < count; index++ {
		state := joinOrderDPState{
			rows: uint64(index/3 + 1),
			work: uint64((index*71 + 19) % (count*2 + 7)),
			order: []int{index % 17, (index * 11) % 23},
			distinct: map[string]uint64{"customer": uint64(index%13 + 1), "region": uint64(index%7 + 1)},
			maxFrequency: map[string]uint64{"customer": uint64(index%5 + 1), "region": uint64(index%3 + 1)},
			feedbackApplied: index%6 != 0,
			confidenceLineage: uint16(index % 16),
		}
		candidates = append(candidates, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
		// Work is intentionally excluded from the signature. These duplicate
		// paths verify that the best representative wins regardless of order.
		if index%3 == 0 {
			duplicate := state
			duplicate.work += uint64(count + index + 1)
			candidates = append(candidates, joinOrderDPRankedState{
				state: duplicate,
				signature: joinOrderStateSignature(duplicate),
			})
		}
	}
	return candidates
}

func assertJoinOrderFrontierMatchesOracle(t *testing.T, got, want map[string]joinOrderDPState) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("retained size=%d, oracle=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists {
			t.Fatalf("oracle signature %q missing from retained frontier", signature)
		}
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("signature %q differs: got work=%d heuristic=%t, want work=%d heuristic=%t",
				signature, actual.work, actual.heuristic, expected.work, expected.heuristic)
		}
	}
}

func TestJoinOrderFrontierTopKMatchesSortedOracle(t *testing.T) {
	stableRank := make([]int, 32)
	for index := range stableRank {
		stableRank[index] = (index * 29) % 37
	}
	for _, count := range []int{3, 17, 33, 65, 129, 257} {
		candidates := joinOrderFrontierRetentionOracleFixture(count)
		for _, limit := range []int{1, 4, 16, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				for _, reverse := range []bool{false, true} {
					input := append([]joinOrderDPRankedState(nil), candidates...)
					if reverse {
						for left, right := 0, len(input)-1; left < right; left, right = left+1, right-1 {
							input[left], input[right] = input[right], input[left]
						}
					}
					want := joinOrderFrontierRetentionSortedOracle(input, limit, reserveBaseline, stableRank)
					name := fmt.Sprintf("count-%d/limit-%d/baseline-%t/reverse-%t", count, limit, reserveBaseline, reverse)
					t.Run(name+"/ranked-source", func(t *testing.T) {
						got := retainJoinOrderDPFrontierGeneratedWithStableRank(
							joinOrderFrontierCandidateSource{ranked: input},
							limit, reserveBaseline, stableRank,
						)
						assertJoinOrderFrontierMatchesOracle(t, got, want)
					})
					states := make([]joinOrderDPState, len(input))
					for index := range input {
						states[index] = input[index].state
					}
					t.Run(name+"/state-source", func(t *testing.T) {
						got := retainJoinOrderDPFrontierGeneratedWithStableRank(
							joinOrderFrontierCandidateSource{
								states: states,
								workspace: new(joinOrderSignatureWorkspace),
							},
							limit, reserveBaseline, stableRank,
						)
						assertJoinOrderFrontierMatchesOracle(t, got, want)
					})
				}
			}
		}
	}
}


// TestJoinOrderFrontierTopKPermutationInvariant verifies that bounded retention
// is independent of candidate arrival order, not merely of forward/reverse order.
func TestJoinOrderFrontierTopKPermutationInvariant(t *testing.T) {
	stableRank := make([]int, 32)
	for index := range stableRank {
		stableRank[index] = (index * 29) % 37
	}
	workspace := new(joinOrderSignatureWorkspace)
	for _, count := range []int{17, 65, 129, 257} {
		candidates := joinOrderFrontierRetentionOracleFixture(count)
		for _, limit := range []int{1, 4, 16, 32, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				want := joinOrderFrontierRetentionSortedOracle(candidates, limit, reserveBaseline, stableRank)
				for seed := int64(0); seed < 12; seed++ {
					input := append([]joinOrderDPRankedState(nil), candidates...)
					rng := rand.New(rand.NewSource(seed + int64(count*1000+limit*10)))
					rng.Shuffle(len(input), func(i, j int) {
						input[i], input[j] = input[j], input[i]
					})
					name := fmt.Sprintf("count-%d/limit-%d/baseline-%t/seed-%d",
						count, limit, reserveBaseline, seed)
					t.Run(name+"/ranked-source", func(t *testing.T) {
						got := retainJoinOrderDPFrontierGeneratedWithStableRank(
							joinOrderFrontierCandidateSource{ranked: input},
							limit, reserveBaseline, stableRank,
						)
						assertJoinOrderFrontierMatchesOracle(t, got, want)
					})

					states := make([]joinOrderDPState, len(input))
					for index := range input {
						states[index] = input[index].state
					}
					t.Run(name+"/state-source-reused-workspace", func(t *testing.T) {
						got := retainJoinOrderDPFrontierGeneratedWithStableRank(
							joinOrderFrontierCandidateSource{states: states, workspace: workspace},
							limit, reserveBaseline, stableRank,
						)
						assertJoinOrderFrontierMatchesOracle(t, got, want)
					})
				}
			}
		}
	}
}


// joinOrderFrontierBenchmarkSink prevents the benchmark result from being
// optimized away while keeping benchmark allocations representative.
var joinOrderFrontierBenchmarkSink map[string]joinOrderDPState

func BenchmarkJoinOrderFrontierTopKRetention(b *testing.B) {
	stableRank := make([]int, 32)
	for index := range stableRank {
		stableRank[index] = (index * 29) % 37
	}

	for _, count := range []int{64, 256, 1024, 4096} {
		ranked := joinOrderFrontierRetentionOracleFixture(count)
		states := make([]joinOrderDPState, len(ranked))
		for index := range ranked {
			states[index] = ranked[index].state
		}

		for _, limit := range []int{16, 64} {
			for _, reserveBaseline := range []bool{false, true} {
				name := fmt.Sprintf("n-%d/k-%d/baseline-%t", count, limit, reserveBaseline)
				b.Run(name+"/ranked", func(b *testing.B) {
					source := joinOrderFrontierCandidateSource{ranked: ranked}
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						joinOrderFrontierBenchmarkSink = retainJoinOrderDPFrontierGeneratedWithStableRank(
							source, limit, reserveBaseline, stableRank,
						)
					}
				})
				b.Run(name+"/state-workspace", func(b *testing.B) {
					source := joinOrderFrontierCandidateSource{
						states: states,
						workspace: new(joinOrderSignatureWorkspace),
					}
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						joinOrderFrontierBenchmarkSink = retainJoinOrderDPFrontierGeneratedWithStableRank(
							source, limit, reserveBaseline, stableRank,
						)
					}
				})
			}
		}
	}
}

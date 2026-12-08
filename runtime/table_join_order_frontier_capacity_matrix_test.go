package runtime

import (
	"fmt"
	"sort"
	"testing"
)

func joinOrderFrontierCapacityReference(candidates []joinOrderDPRankedState, limit int, reserveBaseline bool) map[string]joinOrderDPState {
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
			return order < 0
		}
		return left.signature < right.signature
	}
	best := make(map[string]joinOrderDPRankedState, len(candidates))
	for _, candidate := range candidates {
		current, exists := best[candidate.signature]
		if !exists || less(candidate, current) {
			best[candidate.signature] = candidate
		}
	}
	ranked := make([]joinOrderDPRankedState, 0, len(best))
	for _, candidate := range best {
		ranked = append(ranked, candidate)
	}
	sort.Slice(ranked, func(i, j int) bool { return less(ranked[i], ranked[j]) })

	kept := make(map[string]joinOrderDPState, limit)
	if reserveBaseline {
		for _, candidate := range ranked {
			if !candidate.state.feedbackApplied {
				state := candidate.state
				state.heuristic = true
				kept[candidate.signature] = state
				break
			}
		}
	}
	for _, candidate := range ranked {
		if len(kept) >= limit {
			break
		}
		if _, exists := kept[candidate.signature]; exists {
			continue
		}
		state := candidate.state
		state.heuristic = true
		kept[candidate.signature] = state
	}
	return kept
}

func TestJoinOrderFrontierCapacityMatrixMatchesReferenceAndMeasuresDiversity(t *testing.T) {
	const candidateCount = 4096
	const uniqueStates = 1024
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for i := range candidates {
		stateID := (i * 811) % uniqueStates
		feedback := stateID%5 == 0
		// Repeated statistical states deliberately arrive with different path
		// work and order values; the best representative may arrive late.
		work := uint64((i*7919 + stateID*37) % 200000)
		order := []int{(stateID + i/uniqueStates) % 12, (stateID*7 + i/uniqueStates) % 12}
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				rows: uint64(stateID + 1), work: work, order: order,
				distinct: map[string]uint64{"key": uint64(stateID%97 + 1)},
				feedbackApplied: feedback,
			},
			signature: fmt.Sprintf("state-%04d-feedback-%t", stateID, feedback),
		}
	}

	for _, limit := range []int{16, 32, 64, 128, 256} {
		t.Run(fmt.Sprintf("K_%d", limit), func(t *testing.T) {
			got := retainJoinOrderDPFrontierRanked(candidates, limit, true)
			want := joinOrderFrontierCapacityReference(candidates, limit, true)
			if len(got) != len(want) {
				t.Fatalf("frontier size=%d, reference=%d", len(got), len(want))
			}
			if len(got) > limit {
				t.Fatalf("frontier size=%d exceeds capacity=%d", len(got), limit)
			}
			for signature, expected := range want {
				actual, exists := got[signature]
				if !exists {
					t.Fatalf("frontier omitted reference signature %q", signature)
				}
				if actual.work != expected.work ||
					compareJoinOrderRelationOrder(actual.order, expected.order) != 0 ||
					actual.feedbackApplied != expected.feedbackApplied ||
					actual.heuristic != expected.heuristic {
					t.Fatalf("signature %q retained %+v, want %+v", signature, actual, expected)
				}
			}

			firstRelation := make(map[int]struct{})
			orderPrefixes := make(map[string]struct{})
			feedbackCount := 0
			bestWork := ^uint64(0)
			for _, state := range got {
				if len(state.order) > 0 {
					firstRelation[state.order[0]] = struct{}{}
					orderPrefixes[fmt.Sprintf("%d/%d", state.order[0], state.order[len(state.order)-1])] = struct{}{}
				}
				if state.feedbackApplied {
					feedbackCount++
				}
				if state.work < bestWork {
					bestWork = state.work
				}
			}
			t.Logf("capacity=%d retained=%d distinct_first_relations=%d distinct_order_endpoints=%d feedback_lineages=%d best_work=%d",
				limit, len(got), len(firstRelation), len(orderPrefixes), feedbackCount, bestWork)
			if len(got) == 0 {
				t.Fatal("frontier unexpectedly empty")
			}
		})
	}
}

func BenchmarkJoinOrderFrontierCapacityMatrix(b *testing.B) {
	const candidateCount = 4096
	const uniqueStates = 1024
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for i := range candidates {
		stateID := (i * 811) % uniqueStates
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				rows: uint64(stateID + 1),
				work: uint64((i*7919 + stateID*37) % 200000),
				order: []int{stateID % 12, (stateID * 7) % 12},
				distinct: map[string]uint64{"key": uint64(stateID%97 + 1)},
				feedbackApplied: stateID%5 == 0,
			},
			signature: fmt.Sprintf("state-%04d-feedback-%t", stateID, stateID%5 == 0),
		}
	}
	for _, limit := range []int{16, 32, 64, 128, 256} {
		b.Run(fmt.Sprintf("K_%d", limit), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				frontier := retainJoinOrderDPFrontierRanked(candidates, limit, true)
				if len(frontier) == 0 {
					b.Fatal("empty frontier")
				}
			}
		})
	}
}

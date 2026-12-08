package runtime

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
)

func TestJoinOrderFrontierUsesStableRelationRankForTopK(t *testing.T) {
	// Caller indexes deliberately disagree with stable relation-name order.
	stableRank := []int{3, 0, 4, 1, 2}
	candidates := make([]joinOrderDPRankedState, 0, 96)
	for i := 0; i < 96; i++ {
		order := []int{i % len(stableRank), (i*3 + 1) % len(stableRank)}
		candidates = append(candidates, joinOrderDPRankedState{
			state: joinOrderDPState{
				work: 7,
				rows: uint64(i + 1),
				order: order,
			},
			signature: fmt.Sprintf("sig-%03d", i),
		})
	}

	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		if order := compareJoinOrderByStableRank(left.state.order, right.state.order, stableRank); order != 0 {
			return order < 0
		}
		return left.signature < right.signature
	}
	expected := append([]joinOrderDPRankedState(nil), candidates...)
	sort.Slice(expected, func(i, j int) bool { return less(expected[i], expected[j]) })
	expected = expected[:24]

	got := retainJoinOrderDPFrontierGeneratedWithStableRank(
		joinOrderFrontierCandidateSource{ranked: candidates}, 24, false, stableRank)
	if len(got) != len(expected) {
		t.Fatalf("frontier size = %d, want %d", len(got), len(expected))
	}
	want := make(map[string]joinOrderDPState, len(expected))
	for _, item := range expected {
		state := item.state
		state.heuristic = true
		want[item.signature] = state
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stable-rank Top-K differs from sorted reference\ngot=%v\nwant=%v", got, want)
	}
}

func TestCompareJoinOrderByStableRankIgnoresCallerIndexOrder(t *testing.T) {
	// The logical order [A, B] is represented as [2, 0] in one index
	// namespace and [1, 2] in another. Both must compare identically.
	leftRanks := []int{2, 0, 1}
	rightRanks := []int{4, 1, 2}
	left := []int{2, 0}
	right := []int{1, 2}
	if got := compareJoinOrderByStableRank(left, right, leftRanks); got != 0 {
		t.Fatalf("equivalent logical sequences compare as %d, want 0", got)
	}
	if got := compareJoinOrderByStableRank(left, right, rightRanks); got != 0 {
		t.Fatalf("same logical sequences compare as %d in second namespace, want 0", got)
	}
}

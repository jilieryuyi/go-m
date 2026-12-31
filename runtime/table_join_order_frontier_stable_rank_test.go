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
	// The logical order [A, B] precedes [B, A]. Callers may number the same
	// relations differently, so each index namespace needs its own rank table;
	// the comparison result must nevertheless agree. compareJoinOrderByStableRank
	// indexes stableRank by relation id, so both sequences in one call must
	// belong to the namespace that table describes.
	firstRanks := []int{2, 0, 1}  // A=2, B=0; rank(A)=1 < rank(B)=2
	secondRanks := []int{4, 1, 2} // A=1, B=2; rank(A)=1 < rank(B)=2
	if got := compareJoinOrderByStableRank([]int{2, 0}, []int{0, 2}, firstRanks); got != -1 {
		t.Fatalf("[A,B] vs [B,A] compares as %d in the first namespace, want -1", got)
	}
	if got := compareJoinOrderByStableRank([]int{1, 2}, []int{2, 1}, secondRanks); got != -1 {
		t.Fatalf("[A,B] vs [B,A] compares as %d in the second namespace, want -1", got)
	}
	// Caller-local index magnitude must not influence the result.
	if got := compareJoinOrderByStableRank([]int{0, 2}, []int{2, 0}, firstRanks); got != 1 {
		t.Fatalf("[B,A] vs [A,B] compares as %d, want 1", got)
	}
}

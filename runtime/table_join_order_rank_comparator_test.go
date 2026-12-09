package runtime

import (
	"math/rand"
	"strconv"
	"testing"
)

func referenceJoinOrderDPStateRank(left, right joinOrderDPState, stableRank []int) int {
	if left.work < right.work {
		return -1
	}
	if left.work > right.work {
		return 1
	}
	order := compareJoinOrderRelationOrder(left.order, right.order)
	if len(stableRank) > 0 {
		order = compareJoinOrderByStableRank(left.order, right.order, stableRank)
	}
	return order
}

func TestCompareJoinOrderDPStateRankMatchesReference(t *testing.T) {
	random := rand.New(rand.NewSource(1604))
	for scenario := 0; scenario < 5000; scenario++ {
		rank := make([]int, 24)
		for i := range rank {
			rank[i] = i
		}
		random.Shuffle(len(rank), func(i, j int) { rank[i], rank[j] = rank[j], rank[i] })
		left := joinOrderDPState{work: uint64(random.Intn(8))}
		right := joinOrderDPState{work: uint64(random.Intn(8))}
		left.order = make([]int, random.Intn(13))
		right.order = make([]int, random.Intn(13))
		for i := range left.order { left.order[i] = random.Intn(len(rank)) }
		for i := range right.order { right.order[i] = random.Intn(len(rank)) }

		for _, stableRank := range [][]int{nil, rank} {
			got := compareJoinOrderDPStateRank(left, right, stableRank)
			want := referenceJoinOrderDPStateRank(left, right, stableRank)
			if got != want {
				t.Fatalf("scenario=%d stable=%t: got %d, want %d; left=%v right=%v",
					scenario, len(stableRank) > 0, got, want, left.order, right.order)
			}
		}
	}
}

func TestCompareJoinOrderDPStateRankStableOrderOverridesLocalIndexes(t *testing.T) {
	stableRank := []int{2, 0, 1}
	left := joinOrderDPState{work: 10, order: []int{0, 2}}
	right := joinOrderDPState{work: 10, order: []int{1, 0}}
	if got := compareJoinOrderDPStateRank(left, right, stableRank); got >= 0 {
		t.Fatalf("stable-rank comparison = %d, want left before right", got)
	}
	if got := compareJoinOrderDPStateRank(left, right, nil); got <= 0 {
		t.Fatalf("local-index comparison = %d, want right before left", got)
	}
}

func BenchmarkCompareJoinOrderDPStateRank(b *testing.B) {
	stableRank := make([]int, 32)
	for i := range stableRank { stableRank[i] = len(stableRank)-i }
	left := joinOrderDPState{work: 100, order: []int{1, 7, 3, 9, 2, 8, 4, 6, 5, 0, 11, 13}}
	right := joinOrderDPState{work: 100, order: []int{1, 7, 3, 9, 2, 8, 4, 6, 5, 0, 11, 14}}
	b.Run("stable-rank", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			joinOrderDPStateRankBenchmarkSink = compareJoinOrderDPStateRank(left, right, stableRank)
		}
	})
	b.Run("local-index", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			joinOrderDPStateRankBenchmarkSink = compareJoinOrderDPStateRank(left, right, nil)
		}
	})
	b.Run("stable-rank-reference", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			joinOrderDPStateRankBenchmarkSink = referenceJoinOrderDPStateRank(left, right, stableRank)
		}
	})
}

var joinOrderDPStateRankBenchmarkSink int

func Example_compareJoinOrderDPStateRank() {
	left := joinOrderDPState{work: 5, order: []int{0, 2}}
	right := joinOrderDPState{work: 5, order: []int{1, 0}}
	ranks := []int{2, 0, 1}
	println(strconv.Itoa(compareJoinOrderDPStateRank(left, right, ranks)))
	// Output: -1
}

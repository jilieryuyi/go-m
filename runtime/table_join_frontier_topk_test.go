package runtime

import (
	"fmt"
	"sort"
	"testing"
)

func TestJoinOrderFrontierRankedMatchesReferenceTopKWithDuplicates(t *testing.T) {
	const candidateCount = 2048
	const frontierLimit = 64
	candidates := make([]joinOrderDPRankedState, candidateCount)
	for i := range candidates {
		signature := fmt.Sprintf("sig-%03d", (i*73)%257)
		work := uint64((i*997)%4093 + 1)
		candidates[i] = joinOrderDPRankedState{
			state: joinOrderDPState{rows: uint64(i + 1), work: work, order: []int{i % 12, (i * 7) % 12, (i * 11) % 12}},
			signature: signature,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work { return left.state.work < right.state.work }
		if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 { return order < 0 }
		return left.signature < right.signature
	}
	bestBySignature := make(map[string]joinOrderDPRankedState)
	for _, candidate := range candidates {
		current, exists := bestBySignature[candidate.signature]
		if !exists || less(candidate, current) { bestBySignature[candidate.signature] = candidate }
	}
	expected := make([]joinOrderDPRankedState, 0, len(bestBySignature))
	for _, candidate := range bestBySignature { expected = append(expected, candidate) }
	sort.Slice(expected, func(i, j int) bool { return less(expected[i], expected[j]) })
	if len(expected) > frontierLimit { expected = expected[:frontierLimit] }
	got := retainJoinOrderDPFrontierRanked(candidates, frontierLimit, false)
	if len(got) != len(expected) { t.Fatalf("frontier size = %d, want %d", len(got), len(expected)) }
	for _, candidate := range expected {
		actual, exists := got[candidate.signature]
		if !exists { t.Fatalf("frontier omitted expected signature %q", candidate.signature) }
		if actual.work != candidate.state.work || compareJoinOrderRelationOrder(actual.order, candidate.state.order) != 0 {
			t.Fatalf("signature %q retained (%d, %v), want (%d, %v)", candidate.signature, actual.work, actual.order, candidate.state.work, candidate.state.order)
		}
		if !actual.heuristic { t.Fatalf("pruned frontier state %q was not marked heuristic", candidate.signature) }
	}
}

func TestJoinOrderFrontierRankedKeepsBestDuplicateWhenItArrivesLate(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{state: joinOrderDPState{work: 1, order: []int{0}}, signature: "a"},
		{state: joinOrderDPState{work: 2, order: []int{1}}, signature: "b"},
		{state: joinOrderDPState{work: 3, order: []int{2}}, signature: "c"},
		{state: joinOrderDPState{work: 100, order: []int{3}}, signature: "late"},
		{state: joinOrderDPState{work: 0, order: []int{4}}, signature: "late"},
	}
	got := retainJoinOrderDPFrontierRanked(candidates, 2, false)
	if state, ok := got["late"]; !ok || state.work != 0 { t.Fatalf("late improved duplicate not retained: state=%+v found=%t", state, ok) }
}

func BenchmarkJoinOrderFrontierRetention(b *testing.B) {
	for _, count := range []int{128, 1024, 4096} {
		for _, distinctRatio := range []int{100, 25} {
			name := fmt.Sprintf("candidates_%04d/distinct_%d_pct", count, distinctRatio)
			b.Run(name, func(b *testing.B) {
				candidates := make([]joinOrderDPRankedState, count)
				distinct := count * distinctRatio / 100
				if distinct < 1 { distinct = 1 }
				for i := range candidates {
					candidates[i] = joinOrderDPRankedState{
						state: joinOrderDPState{rows: uint64(i + 1), work: uint64((i*7919)%100000 + 1), order: []int{i % 12, (i * 5) % 12, (i * 7) % 12}},
						signature: fmt.Sprintf("sig-%05d", (i*37)%distinct),
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					frontier := retainJoinOrderDPFrontierRanked(candidates, 128, false)
					if len(frontier) == 0 { b.Fatal("empty frontier") }
				}
			})
		}
	}
}

package runtime

import (
	"fmt"
	"testing"
)

func joinOrderFrontierEvictionLinearWorstIndex(items []joinOrderDPRankedState, stableRank []int) int {
	if len(items) == 0 {
		return -1
	}
	worst := 0
	for index := 1; index < len(items); index++ {
		if compareJoinOrderDPRankedState(items[index], items[worst], stableRank) > 0 {
			worst = index
		}
	}
	return worst
}

func joinOrderFrontierEvictionLinearRemoveSignature(items []joinOrderDPRankedState, signature string) ([]joinOrderDPRankedState, bool) {
	for index := range items {
		if items[index].signature != signature {
			continue
		}
		last := len(items) - 1
		items[index] = items[last]
		items[last] = joinOrderDPRankedState{}
		return items[:last], true
	}
	return items, false
}

func TestJoinOrderFrontierEvictionStrategiesMatchEventOracle(t *testing.T) {
	stableRank := make([]int, 32)
	for index := range stableRank {
		stableRank[index] = (index * 29) % 37
	}
	sizes := []int{0, 1, 2, 3, 15, 16, 31, 32, 33, 63, 64, 65, 127, 128, 257}

	for scenario, size := range sizes {
		for _, reserveBaseline := range []bool{false, true} {
			states := make(map[string]joinOrderDPState, size)
			for index := 0; index < size; index++ {
				states[fmt.Sprintf("oracle-%02d-%04d", scenario, index)] = joinOrderDPState{
					work: uint64((scenario*101 + index*43) % 97),
					rows: uint64((index*17 + scenario) % 113),
					order: []int{(index + scenario) % len(stableRank), (index*7 + scenario) % len(stableRank)},
					distinct: map[string]uint64{"k": uint64(index%5 + 1)},
					maxFrequency: map[string]uint64{"k": uint64(index%7 + 1)},
					feedbackApplied: (index+scenario)%5 != 0,
				}
			}

			heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, reserveBaseline, stableRank)
			oracle := make([]joinOrderDPRankedState, 0, len(heap.items))
			for signature, state := range states {
				if reserveBaseline && !state.feedbackApplied {
					continue
				}
				oracle = append(oracle, joinOrderDPRankedState{state: state, signature: signature})
			}

			// Remove a deterministic subset, including duplicate and missing
			// signatures, to model reservation protection and idempotency.
			for index := 0; index < size; index += 4 {
				signature := fmt.Sprintf("oracle-%02d-%04d", scenario, index)
				var expected bool
				oracle, expected = joinOrderFrontierEvictionLinearRemoveSignature(oracle, signature)
				if got := heap.remove(signature); got != expected {
					t.Fatalf("scenario=%d size=%d reserve=%t remove %q: got=%t want=%t",
						scenario, size, reserveBaseline, signature, got, expected)
				}
				if heap.remove(signature) {
					t.Fatalf("scenario=%d size=%d reserve=%t duplicate remove %q succeeded",
						scenario, size, reserveBaseline, signature)
				}
			}
			if heap.remove("missing-signature") {
				t.Fatalf("scenario=%d size=%d reserve=%t missing remove succeeded",
					scenario, size, reserveBaseline)
			}

			for event := 0; len(oracle) > 0; event++ {
				worst := joinOrderFrontierEvictionLinearWorstIndex(oracle, stableRank)
				want := oracle[worst]
				got, ok := heap.popWorst()
				if !ok || got.signature != want.signature {
					t.Fatalf("scenario=%d size=%d reserve=%t event=%d: heap=%q/%t oracle=%q",
						scenario, size, reserveBaseline, event, got.signature, ok, want.signature)
				}
				last := len(oracle) - 1
				oracle[worst] = oracle[last]
				oracle[last] = joinOrderDPRankedState{}
				oracle = oracle[:last]

				if len(heap.items) != len(heap.index) {
					t.Fatalf("scenario=%d event=%d: heap/index length mismatch %d/%d",
						scenario, event, len(heap.items), len(heap.index))
				}
				for itemIndex, item := range heap.items {
					if mapped, exists := heap.index[item.signature]; !exists || mapped != itemIndex {
						t.Fatalf("scenario=%d event=%d: stale index for %q", scenario, event, item.signature)
					}
					left, right := itemIndex*2+1, itemIndex*2+2
					if left < len(heap.items) && heap.worse(heap.items[left], item) {
						t.Fatalf("scenario=%d event=%d: left-child heap invariant failed at %d", scenario, event, itemIndex)
					}
					if right < len(heap.items) && heap.worse(heap.items[right], item) {
						t.Fatalf("scenario=%d event=%d: right-child heap invariant failed at %d", scenario, event, itemIndex)
					}
				}
			}
			if _, ok := heap.popWorst(); ok {
				t.Fatalf("scenario=%d size=%d reserve=%t: pop from empty heap succeeded",
					scenario, size, reserveBaseline)
			}
		}
	}
}

func TestJoinOrderFrontierEvictionHeapTieBreakMatchesLinearOracle(t *testing.T) {
	states := map[string]joinOrderDPState{
		"tie-c": {work: 7, rows: 11, order: []int{1, 2}, feedbackApplied: true},
		"tie-a": {work: 7, rows: 11, order: []int{1, 2}, feedbackApplied: true},
		"tie-b": {work: 7, rows: 11, order: []int{1, 2}, feedbackApplied: true},
	}
	heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
	oracle := make([]joinOrderDPRankedState, 0, len(states))
	for signature, state := range states {
		oracle = append(oracle, joinOrderDPRankedState{state: state, signature: signature})
	}
	for len(oracle) > 0 {
		worst := joinOrderFrontierEvictionLinearWorstIndex(oracle, nil)
		want := oracle[worst]
		got, ok := heap.popWorst()
		if !ok || got.signature != want.signature {
			t.Fatalf("tie-break mismatch: got %q/%t want %q", got.signature, ok, want.signature)
		}
		last := len(oracle) - 1
		oracle[worst] = oracle[last]
		oracle[last] = joinOrderDPRankedState{}
		oracle = oracle[:last]
	}
}

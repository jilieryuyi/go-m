package runtime

import (
	"fmt"
	"testing"
)

type joinOrderFrontierReservationBenchmarkWorkload struct {
	states    map[string]joinOrderDPState
	protected []string
	incoming  []joinOrderDPRankedState
}

func newJoinOrderFrontierReservationBenchmarkWorkload(size, operations int) joinOrderFrontierReservationBenchmarkWorkload {
	states := make(map[string]joinOrderDPState, size)
	eligible := make([]string, 0, size)
	for index := 0; index < size; index++ {
		signature := fmt.Sprintf("reservation-existing-%05d", index)
		state := joinOrderDPState{
			work: uint64((index * 7919) % (size + 17)),
			rows: uint64(index + 1),
			order: []int{index % 31, (index * 7) % 37},
			feedbackApplied: index%5 != 0,
		}
		states[signature] = state
		if state.feedbackApplied {
			eligible = append(eligible, signature)
		}
	}
	if operations > len(eligible) {
		operations = len(eligible)
	}
	workload := joinOrderFrontierReservationBenchmarkWorkload{
		states: states,
		protected: make([]string, 0, operations),
		incoming: make([]joinOrderDPRankedState, 0, operations),
	}
	for index := 0; index < operations; index++ {
		workload.protected = append(workload.protected, eligible[(index*37)%len(eligible)])
		state := joinOrderDPState{
			work: uint64(size + operations + index + 1),
			rows: uint64(size*3 + index + 1),
			order: []int{(index * 11) % 43, (index * 13) % 47},
			feedbackApplied: true,
		}
		workload.incoming = append(workload.incoming, joinOrderDPRankedState{
			signature: fmt.Sprintf("reservation-incoming-%05d", index),
			state: state,
		})
	}
	return workload
}

func runJoinOrderFrontierReservationHeap(workload joinOrderFrontierReservationBenchmarkWorkload) map[string]joinOrderDPState {
	kept := make(map[string]joinOrderDPState, len(workload.states))
	for signature, state := range workload.states {
		kept[signature] = state
	}
	heap := newJoinOrderFrontierEvictionHeapWithStableRank(kept, true, nil)
	for index, protected := range workload.protected {
		heap.remove(protected)
		if victim, ok := heap.popWorst(); ok {
			delete(kept, victim.signature)
		}
		candidate := workload.incoming[index]
		candidate.state.heuristic = true
		kept[candidate.signature] = candidate.state
	}
	return kept
}

func runJoinOrderFrontierReservationLinear(workload joinOrderFrontierReservationBenchmarkWorkload) map[string]joinOrderDPState {
	kept := make(map[string]joinOrderDPState, len(workload.states))
	items := make([]joinOrderDPRankedState, 0, len(workload.states))
	for signature, state := range workload.states {
		kept[signature] = state
		if state.feedbackApplied {
			items = append(items, joinOrderDPRankedState{signature: signature, state: state})
		}
	}
	protected := make(map[string]struct{}, len(workload.protected))
	for index, signature := range workload.protected {
		for itemIndex := range items {
			if items[itemIndex].signature == signature {
				last := len(items) - 1
				items[itemIndex] = items[last]
				items = items[:last]
				break
			}
		}
		protected[signature] = struct{}{}

		if len(items) > 0 {
			worst := 0
			for candidate := 1; candidate < len(items); candidate++ {
				if compareJoinOrderDPStateRank(items[worst].state, items[candidate].state, nil) < 0 ||
					(compareJoinOrderDPStateRank(items[worst].state, items[candidate].state, nil) == 0 &&
						items[worst].signature < items[candidate].signature) {
					worst = candidate
				}
			}
			victim := items[worst]
			delete(kept, victim.signature)
			last := len(items) - 1
			items[worst] = items[last]
			items = items[:last]
		}
		candidate := workload.incoming[index]
		candidate.state.heuristic = true
		kept[candidate.signature] = candidate.state
		protected[candidate.signature] = struct{}{}
	}
	return kept
}

// BenchmarkJoinOrderFrontierReservationLifecycle compares complete setup and
// reservation-event costs with baseline candidates excluded from eviction.
// Each event protects one existing candidate and admits one fresh candidate,
// evicting the worst remaining eligible state when possible.
func BenchmarkJoinOrderFrontierReservationLifecycle(b *testing.B) {
	for _, size := range []int{16, 32, 64, 128, 256, 512} {
		for _, operationPercent := range []int{1, 5, 10, 25, 50} {
			operations := size * operationPercent / 100
			if operations == 0 {
				operations = 1
			}
			workload := newJoinOrderFrontierReservationBenchmarkWorkload(size, operations)
			name := fmt.Sprintf("frontier-%d/reservations-%d", size, operations)
			b.Run("indexed-heap/"+name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					_ = runJoinOrderFrontierReservationHeap(workload)
				}
			})
			b.Run("linear-scan/"+name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					_ = runJoinOrderFrontierReservationLinear(workload)
				}
			})
		}
	}
}

func TestJoinOrderFrontierReservationBenchmarkStrategiesMatch(t *testing.T) {
	for _, size := range []int{16, 32, 64, 128} {
		for _, operations := range []int{1, size / 4, size / 2} {
			workload := newJoinOrderFrontierReservationBenchmarkWorkload(size, operations)
			heapKept := runJoinOrderFrontierReservationHeap(workload)
			linearKept := runJoinOrderFrontierReservationLinear(workload)
			if len(heapKept) != len(linearKept) {
				t.Fatalf("size=%d operations=%d: heap kept %d, linear kept %d",
					size, operations, len(heapKept), len(linearKept))
			}
			for signature, state := range heapKept {
				other, exists := linearKept[signature]
				if !exists {
					t.Fatalf("size=%d operations=%d: linear strategy lost %q",
						size, operations, signature)
				}
				if compareJoinOrderDPStateRank(state, other, nil) != 0 ||
					state.heuristic != other.heuristic ||
					state.feedbackApplied != other.feedbackApplied {
					t.Fatalf("size=%d operations=%d: state mismatch for %q",
						size, operations, signature)
				}
			}
			for signature, state := range workload.states {
				if !state.feedbackApplied {
					if _, exists := heapKept[signature]; !exists {
						t.Fatalf("heap strategy evicted reserved baseline %q", signature)
					}
					if _, exists := linearKept[signature]; !exists {
						t.Fatalf("linear strategy evicted reserved baseline %q", signature)
					}
				}
			}
		}
	}
}

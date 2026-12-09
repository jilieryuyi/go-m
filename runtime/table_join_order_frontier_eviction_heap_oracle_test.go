package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderFrontierEvictionHeapMatchesLinearEventOracle(t *testing.T) {
	for scenario := 0; scenario < 48; scenario++ {
		for _, reserveBaseline := range []bool{false, true} {
			states := make(map[string]joinOrderDPState, 96)
			for i := 0; i < 96; i++ {
				state := joinOrderDPState{
					work: uint64((scenario*31 + i*17) % 211),
					rows: uint64(100 + i),
					order: []int{(i + scenario) % 11, (i*7 + scenario) % 13},
					feedbackApplied: (i+scenario)%7 != 0,
				}
				states[fmt.Sprintf("s-%03d", i)] = state
			}
			less := func(left, right joinOrderDPRankedState) bool {
				if left.state.work != right.state.work {
					return left.state.work < right.state.work
				}
				if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
					return order < 0
				}
				return left.signature < right.signature
			}
			heap := newJoinOrderFrontierEvictionHeap(states, reserveBaseline, less)
			oracle := make(map[string]joinOrderDPRankedState, len(states))
			for signature, state := range states {
				if reserveBaseline && !state.feedbackApplied {
					continue
				}
				oracle[signature] = joinOrderDPRankedState{signature: signature, state: state}
			}
			assertHeapIndex := func(event string) {
				t.Helper()
				if len(heap.items) != len(heap.index) {
					t.Fatalf("scenario=%d baseline=%t event=%s: heap/index size mismatch: %d/%d",
						scenario, reserveBaseline, event, len(heap.items), len(heap.index))
				}
				for index, item := range heap.items {
					mappedIndex, exists := heap.index[item.signature]
					if !exists || mappedIndex != index {
						t.Fatalf("scenario=%d baseline=%t event=%s: stale index for %q",
							scenario, reserveBaseline, event, item.signature)
					}
					left := index*2 + 1
					right := left + 1
					if left < len(heap.items) && heap.worse(heap.items[left], item) {
						t.Fatalf("scenario=%d baseline=%t event=%s: left child outranks heap root at %d",
							scenario, reserveBaseline, event, index)
					}
					if right < len(heap.items) && heap.worse(heap.items[right], item) {
						t.Fatalf("scenario=%d baseline=%t event=%s: right child outranks heap root at %d",
							scenario, reserveBaseline, event, index)
					}
				}
			}
			assertHeapIndex("initial")

			// Explicit removals model a reservation becoming protected. A
			// protected signature must never reappear in later eviction events.
			for i := 0; i < 12; i++ {
				signature := fmt.Sprintf("s-%03d", (i*19+scenario)%96)
				_, eligible := oracle[signature]
				removed := heap.remove(signature)
				if removed != eligible {
					t.Fatalf("scenario=%d baseline=%t remove %q: got %t want %t",
						scenario, reserveBaseline, signature, removed, eligible)
				}
				delete(oracle, signature)
				assertHeapIndex("remove-" + signature)
			}
			if heap.remove("not-present") {
				t.Fatalf("scenario=%d baseline=%t: removing missing signature succeeded", scenario, reserveBaseline)
			}

			event := 0
			for len(oracle) > 0 {
				worstSignature := ""
				var worst joinOrderDPRankedState
				found := false
				for signature, candidate := range oracle {
					if !found || less(worst, candidate) {
						worstSignature, worst, found = signature, candidate, true
					}
				}
				got, ok := heap.popWorst()
				if !ok || got.signature != worstSignature {
					t.Fatalf("scenario=%d baseline=%t event=%d: heap popped %q (ok=%t), linear oracle wants %q",
						scenario, reserveBaseline, event, got.signature, ok, worstSignature)
				}
				delete(oracle, worstSignature)
				assertHeapIndex(fmt.Sprintf("pop-%d", event))
				event++
			}
			if _, ok := heap.popWorst(); ok {
				t.Fatalf("scenario=%d baseline=%t: pop from empty heap succeeded", scenario, reserveBaseline)
			}
		}
	}
}


// TestJoinOrderFrontierReservationProtectionLifecycle checks the heap-side
// lifecycle used by the reservation pass: an already-kept winner is removed
// from eviction eligibility exactly once, repeated winner signals are
// idempotent, and baseline states never enter the heap.
func TestJoinOrderFrontierReservationProtectionLifecycle(t *testing.T) {
	states := map[string]joinOrderDPState{
		"baseline-a": {work: 1, feedbackApplied: false},
		"baseline-b": {work: 2, feedbackApplied: false},
		"winner":     {work: 3, feedbackApplied: true},
		"ordinary-a": {work: 4, feedbackApplied: true},
		"ordinary-b": {work: 5, feedbackApplied: true},
	}
	less := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}
	heap := newJoinOrderFrontierEvictionHeap(states, true, less)
	if len(heap.items) != 3 {
		t.Fatalf("baseline states entered eviction heap: got %d items, want 3", len(heap.items))
	}
	if heap.remove("baseline-a") || heap.remove("baseline-b") {
		t.Fatal("baseline candidate unexpectedly became evictable")
	}

	// First winner signal transitions the existing candidate from evictable
	// to protected. A repeated signal must not add it back.
	if !heap.remove("winner") {
		t.Fatal("first winner signal did not remove candidate from eviction heap")
	}
	if heap.remove("winner") {
		t.Fatal("duplicate winner signal removed the same candidate twice")
	}
	if _, exists := heap.index["winner"]; exists {
		t.Fatal("protected winner remains indexed as evictable")
	}
	if len(heap.items) != 2 {
		t.Fatalf("protected winner changed heap size unexpectedly: got %d, want 2", len(heap.items))
	}

	// Once all remaining ordinary candidates are protected, the reservation
	// pass has no legal victim and must skip rather than evict a baseline.
	if !heap.remove("ordinary-a") || !heap.remove("ordinary-b") {
		t.Fatal("failed to protect remaining ordinary candidates")
	}
	if _, ok := heap.popWorst(); ok {
		t.Fatal("heap produced an eviction victim after all candidates were protected")
	}
	for signature := range states {
		if _, exists := heap.index[signature]; exists {
			t.Fatalf("protected or baseline candidate %q remains evictable", signature)
		}
	}
}


func BenchmarkJoinOrderFrontierEvictionHeapReservedCapacity(b *testing.B) {
	for _, baselinePercent := range []int{25, 50, 75, 90} {
		total := 4096
		states := make(map[string]joinOrderDPState, total)
		for index := 0; index < total; index++ {
			states[fmt.Sprintf("reserve-%05d", index)] = joinOrderDPState{
				work: uint64((index * 37) % total),
				feedbackApplied: index >= total*baselinePercent/100,
			}
		}
		b.Run(fmt.Sprintf("baseline-%d-percent", baselinePercent), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				heap := newJoinOrderFrontierEvictionHeap(states, true, nil)
				if len(heap.items) != total-total*baselinePercent/100 {
					b.Fatalf("eligible items = %d", len(heap.items))
				}
			}
		})
	}
}

func BenchmarkJoinOrderFrontierEvictionHeap(b *testing.B) {
	for _, size := range []int{128, 512, 2048, 8192} {
		states := make(map[string]joinOrderDPState, size)
		for i := 0; i < size; i++ {
			signature := fmt.Sprintf("candidate-%05d", i)
			states[signature] = joinOrderDPState{
				work: uint64((i * 7919) % size),
				rows: uint64(size - i),
				order: []int{i % 31, (i * 7) % 37, (i * 13) % 41},
				feedbackApplied: true,
			}
		}
		less := func(left, right joinOrderDPRankedState) bool {
			if left.state.work != right.state.work {
				return left.state.work < right.state.work
			}
			if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
				return order < 0
			}
			return left.signature < right.signature
		}
		b.Run(fmt.Sprintf("heap-build/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				heap := newJoinOrderFrontierEvictionHeap(states, false, less)
				if len(heap.items) != size {
					b.Fatalf("heap size = %d, want %d", len(heap.items), size)
				}
			}
		})
		b.Run(fmt.Sprintf("direct-comparator-build-and-drain/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
				for j := 0; j < size; j++ {
					if _, ok := heap.popWorst(); !ok {
						b.Fatal("heap unexpectedly empty")
					}
				}
			}
		})
		b.Run(fmt.Sprintf("heap-build-and-drain/%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				heap := newJoinOrderFrontierEvictionHeap(states, false, less)
				for j := 0; j < size; j++ {
					if _, ok := heap.popWorst(); !ok {
						b.Fatal("heap unexpectedly empty")
					}
				}
			}
		})
		if size <= 2048 {
			b.Run(fmt.Sprintf("linear-build-and-drain/%d", size), func(b *testing.B) {
				b.ReportAllocs()
				for iteration := 0; iteration < b.N; iteration++ {
					items := make([]joinOrderDPRankedState, 0, size)
					for signature, state := range states {
						items = append(items, joinOrderDPRankedState{state: state, signature: signature})
					}
					for len(items) > 0 {
						worst := 0
						for index := 1; index < len(items); index++ {
							if less(items[worst], items[index]) {
								worst = index
							}
						}
						last := len(items) - 1
						items[worst] = items[last]
						items = items[:last]
					}
				}
			})
		}
	}
}


func TestJoinOrderFrontierEvictionHeapStableRankComparatorMatchesClosure(t *testing.T) {
	stableRank := make([]int, 64)
	for index := range stableRank {
		stableRank[index] = (index * 29) % 67
	}
	for scenario := 0; scenario < 32; scenario++ {
		states := make(map[string]joinOrderDPState, 128)
		for index := 0; index < 128; index++ {
			states[fmt.Sprintf("stable-%03d", index)] = joinOrderDPState{
				work: uint64((scenario*17 + index*11) % 23),
				rows: uint64(index + 1),
				order: []int{(index + scenario) % 64, (index * 7) % 64},
				feedbackApplied: index%9 != 0,
			}
		}
		less := func(left, right joinOrderDPRankedState) bool {
			return compareJoinOrderDPRankedState(left, right, stableRank) < 0
		}
		generic := newJoinOrderFrontierEvictionHeap(states, false, less)
		direct := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, stableRank)
		for event := 0; event < len(states); event++ {
			gotGeneric, okGeneric := generic.popWorst()
			gotDirect, okDirect := direct.popWorst()
			if okGeneric != okDirect || !okGeneric {
				t.Fatalf("scenario=%d event=%d: heap availability mismatch", scenario, event)
			}
			if gotGeneric.signature != gotDirect.signature {
				t.Fatalf("scenario=%d event=%d: generic popped %q, direct popped %q",
					scenario, event, gotGeneric.signature, gotDirect.signature)
			}
		}
		if _, ok := direct.popWorst(); ok {
			t.Fatalf("scenario=%d: direct heap not empty after draining", scenario)
		}
	}
}


func TestJoinOrderFrontierEvictionHeapHoleSiftMaintainsIndexes(t *testing.T) {
	states := make(map[string]joinOrderDPState, 128)
	for index := 0; index < 128; index++ {
		states[fmt.Sprintf("hole-%03d", index)] = joinOrderDPState{
			work: uint64((index * 43) % 71),
			order: []int{index % 17, (index * 5) % 19},
			feedbackApplied: true,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPRankedState(left, right, nil) < 0
	}
	generic := newJoinOrderFrontierEvictionHeap(states, false, less)
	direct := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
	assertValid := func(label string, heap *joinOrderFrontierEvictionHeap) {
		t.Helper()
		if len(heap.items) != len(heap.index) {
			t.Fatalf("%s: items=%d index=%d", label, len(heap.items), len(heap.index))
		}
		for index, item := range heap.items {
			if got, ok := heap.index[item.signature]; !ok || got != index {
				t.Fatalf("%s: signature %q index=%d, map=%d exists=%t", label, item.signature, index, got, ok)
			}
			left := index*2 + 1
			right := left + 1
			if left < len(heap.items) && heap.worse(heap.items[left], item) {
				t.Fatalf("%s: left child outranks parent at index %d", label, index)
			}
			if right < len(heap.items) && heap.worse(heap.items[right], item) {
				t.Fatalf("%s: right child outranks parent at index %d", label, index)
			}
		}
	}
	assertValid("initial-generic", generic)
	assertValid("initial-direct", direct)
	for event := 0; event < 96; event++ {
		signature := fmt.Sprintf("hole-%03d", (event*37)%128)
		removedGeneric := generic.remove(signature)
		removedDirect := direct.remove(signature)
		if removedGeneric != removedDirect {
			t.Fatalf("event=%d signature=%q remove mismatch: generic=%t direct=%t", event, signature, removedGeneric, removedDirect)
		}
		assertValid(fmt.Sprintf("generic-remove-%d", event), generic)
		assertValid(fmt.Sprintf("direct-remove-%d", event), direct)
		if event%3 == 0 {
			gotGeneric, okGeneric := generic.popWorst()
			gotDirect, okDirect := direct.popWorst()
			if okGeneric != okDirect || (okGeneric && gotGeneric.signature != gotDirect.signature) {
				t.Fatalf("event=%d pop mismatch: generic=%q/%t direct=%q/%t",
					event, gotGeneric.signature, okGeneric, gotDirect.signature, okDirect)
			}
			assertValid(fmt.Sprintf("generic-pop-%d", event), generic)
			assertValid(fmt.Sprintf("direct-pop-%d", event), direct)
		}
	}
	for {
		gotGeneric, okGeneric := generic.popWorst()
		gotDirect, okDirect := direct.popWorst()
		if okGeneric != okDirect || (okGeneric && gotGeneric.signature != gotDirect.signature) {
			t.Fatalf("drain mismatch: generic=%q/%t direct=%q/%t",
				gotGeneric.signature, okGeneric, gotDirect.signature, okDirect)
		}
		if !okGeneric {
			break
		}
		assertValid("generic-drain", generic)
		assertValid("direct-drain", direct)
	}
}


func TestJoinOrderFrontierEvictionHeapReservesOnlyEligibleCapacity(t *testing.T) {
	states := make(map[string]joinOrderDPState, 100)
	eligible := 23
	for index := 0; index < 100; index++ {
		states[fmt.Sprintf("capacity-%03d", index)] = joinOrderDPState{
			work: uint64(index),
			feedbackApplied: index < eligible,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPRankedState(left, right, nil) < 0
	}
	reserved := newJoinOrderFrontierEvictionHeap(states, true, less)
	if len(reserved.items) != eligible {
		t.Fatalf("reserved heap length = %d, want %d", len(reserved.items), eligible)
	}
	if cap(reserved.items) != eligible {
		t.Fatalf("reserved heap capacity = %d, want exact eligible capacity %d", cap(reserved.items), eligible)
	}
	if len(reserved.index) != eligible {
		t.Fatalf("reserved heap index size = %d, want %d", len(reserved.index), eligible)
	}
	unreserved := newJoinOrderFrontierEvictionHeap(states, false, less)
	if cap(unreserved.items) != len(states) {
		t.Fatalf("unreserved heap capacity = %d, want %d", cap(unreserved.items), len(states))
	}
}


func TestJoinOrderFrontierEvictionHeapClearsRemovedBackingSlots(t *testing.T) {
	states := make(map[string]joinOrderDPState, 8)
	for index := 0; index < 8; index++ {
		states[fmt.Sprintf("retained-%02d", index)] = joinOrderDPState{
			work: uint64(index + 1),
			rows: uint64(index + 10),
			order: []int{index, index + 1},
			distinct: map[string]uint64{"key": uint64(index + 1)},
			maxFrequency: map[string]uint64{"key": uint64(index + 2)},
			valueFrequency: map[string]map[string]uint64{"key": {"value": uint64(index + 3)}},
			feedbackApplied: true,
		}
	}
	less := func(left, right joinOrderDPRankedState) bool {
		return compareJoinOrderDPRankedState(left, right, nil) < 0
	}
	assertTailCleared := func(label string, heap *joinOrderFrontierEvictionHeap) {
		t.Helper()
		backing := heap.items[:cap(heap.items)]
		for index := len(heap.items); index < len(backing); index++ {
			if item := backing[index]; item.signature != "" || item.state.work != 0 ||
				item.state.rows != 0 || item.state.order != nil ||
				item.state.distinct != nil || item.state.maxFrequency != nil ||
				item.state.valueFrequency != nil {
				t.Fatalf("%s: removed backing slot %d still retains state: %#v", label, index, item)
			}
		}
	}
	removedHeap := newJoinOrderFrontierEvictionHeap(states, false, less)
	if !removedHeap.remove("retained-03") {
		t.Fatal("arbitrary removal failed")
	}
	assertTailCleared("removeAt", removedHeap)

	poppedHeap := newJoinOrderFrontierEvictionHeap(states, false, less)
	for len(poppedHeap.items) > 1 {
		if _, ok := poppedHeap.popWorst(); !ok {
			t.Fatal("popWorst unexpectedly failed")
		}
		assertTailCleared("popWorst", poppedHeap)
	}
	if _, ok := poppedHeap.popWorst(); !ok {
		t.Fatal("single-item popWorst unexpectedly failed")
	}
	assertTailCleared("popWorst-last", poppedHeap)
}


func BenchmarkJoinOrderFrontierEvictionHeapMixedRemovalChurn(b *testing.B) {
	const size = 2048
	states := make(map[string]joinOrderDPState, size)
	for index := 0; index < size; index++ {
		states[fmt.Sprintf("churn-%05d", index)] = joinOrderDPState{
			work: uint64((index * 7919) % size),
			rows: uint64(index + 1),
			order: []int{index % 31, (index * 7) % 37},
			distinct: map[string]uint64{"k": uint64(index + 1)},
			maxFrequency: map[string]uint64{"k": uint64(index%13 + 1)},
			valueFrequency: map[string]map[string]uint64{"k": {"v": uint64(index%17 + 1)}},
			feedbackApplied: true,
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		heap := newJoinOrderFrontierEvictionHeapWithStableRank(states, false, nil)
		for index := 0; index < size/2; index++ {
			heap.remove(fmt.Sprintf("churn-%05d", index*2))
		}
		for len(heap.items) > 0 {
			heap.popWorst()
		}
	}
}

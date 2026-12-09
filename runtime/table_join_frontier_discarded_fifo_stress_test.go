package runtime

import (
	"fmt"
	"testing"
)

// Force the bounded rejected-signature FIFO to wrap several times, then
// revisit signatures whose original entries may have been evicted. The
// final frontier must remain identical to the ranked reservation reference.
func TestJoinOrderFrontierDiscardedSignatureFIFOEvictionDifferential(t *testing.T) {
	const candidateCount = 768
	const limit = 8
	states := make([]joinOrderDPState, 0, candidateCount+96)

	for index := 0; index < candidateCount; index++ {
		// The first candidates are progressively expensive and are displaced
		// as cheaper unique signatures arrive. Later candidates are rejected,
		// producing sustained FIFO churn beyond its 64-entry minimum bound.
		state := joinOrderDPState{
			rows: uint64(1000 + index),
			work: uint64(1_000_000 - index*700),
			order: []int{index % 29, (index*7 + 3) % 29},
			distinct: map[string]uint64{
				fmt.Sprintf("fifo-key-%04d", index): uint64(10 + index),
			},
		}
		states = append(states, state)
	}

	// Revisit old signatures after the FIFO has wrapped. Some revisits are
	// improved enough to enter the retained heap; others remain rejected.
	for index := 0; index < 96; index++ {
		original := states[index*3]
		original.work = uint64(1 + index%11)
		original.rows += 10_000
		states = append(states, original)
	}

	ranked := make([]joinOrderDPRankedState, len(states))
	for index, state := range states {
		ranked[index] = joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		}
	}

	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{
			states: states,
			workspace: new(joinOrderSignatureWorkspace),
		},
		limit, true, nil,
	)
	want := referenceJoinOrderReservation(ranked, limit, true, nil)
	if len(got) != len(want) {
		t.Fatalf("retained count=%d, reference=%d", len(got), len(want))
	}
	for signature, expected := range want {
		actual, exists := got[signature]
		if !exists || actual.rows != expected.rows || actual.work != expected.work ||
			actual.heuristic != expected.heuristic {
			t.Fatalf("FIFO eviction changed winner for signature %q", signature)
		}
	}
}

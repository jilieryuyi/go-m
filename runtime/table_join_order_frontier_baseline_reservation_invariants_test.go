package runtime

import (
	"reflect"
	"testing"
)

func TestJoinOrderFrontierBaselineReservationKeepsBestUnmodifiedLineage(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 0, 20)
	for index := 0; index < 18; index++ {
		state := joinOrderDPState{
			rows: uint64(100 + index),
			work: uint64(index + 1),
			order: []int{index, index + 1},
			feedbackApplied: true,
		}
		candidates = append(candidates, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
	}
	// These two baseline candidates are intentionally more expensive than
	// several feedback candidates. Reservation must retain only the best
	// unmodified-lineage candidate, even when it falls outside ordinary Top-K.
	for _, item := range []struct {
		rows uint64
		work uint64
		order int
	}{
		{rows: 1001, work: 1000, order: 101},
		{rows: 1002, work: 2000, order: 102},
	} {
		state := joinOrderDPState{
			rows: item.rows,
			work: item.work,
			order: []int{item.order},
			feedbackApplied: false,
		}
		candidates = append(candidates, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
	}
	kept := retainJoinOrderDPFrontierRanked(candidates, 4, true)
	if len(kept) != 4 {
		t.Fatalf("retained %d states, want frontier limit 4", len(kept))
	}
	bestBaseline := candidates[len(candidates)-2]
	worstBaseline := candidates[len(candidates)-1]
	if _, exists := kept[bestBaseline.signature]; !exists {
		t.Fatalf("best baseline candidate %q was not reserved", bestBaseline.signature)
	}
	if _, exists := kept[worstBaseline.signature]; exists {
		t.Fatalf("non-best baseline candidate %q unexpectedly retained", worstBaseline.signature)
	}
}

func TestJoinOrderFrontierBaselineReservationIsDeterministicAcrossInputOrder(t *testing.T) {
	base := make([]joinOrderDPRankedState, 0, 40)
	for index := 0; index < 40; index++ {
		state := joinOrderDPState{
			rows: uint64(index + 1),
			work: uint64((index * 29) % 97),
			order: []int{index % 11, index},
			feedbackApplied: index%7 != 0,
		}
		base = append(base, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
	}
	want := retainJoinOrderDPFrontierRanked(base, 12, true)
	wantKeys := make([]string, 0, len(want))
	for signature := range want {
		wantKeys = append(wantKeys, signature)
	}
	// Reverse the source order to challenge heap and baseline tie handling.
	reversed := make([]joinOrderDPRankedState, len(base))
	for index := range base {
		reversed[len(base)-1-index] = base[index]
	}
	got := retainJoinOrderDPFrontierRanked(reversed, 12, true)
	gotKeys := make([]string, 0, len(got))
	for signature := range got {
		gotKeys = append(gotKeys, signature)
	}
	wantSet := make(map[string]struct{}, len(wantKeys))
	for _, signature := range wantKeys {
		wantSet[signature] = struct{}{}
	}
	for _, signature := range gotKeys {
		if _, exists := wantSet[signature]; !exists {
			t.Fatalf("reverse input introduced unexpected signature %q", signature)
		}
		delete(wantSet, signature)
	}
	if len(wantSet) != 0 {
		t.Fatalf("reverse input omitted %d retained signatures", len(wantSet))
	}
}

func TestJoinOrderFrontierBaselineReservationDoesNotInventBaseline(t *testing.T) {
	candidates := make([]joinOrderDPRankedState, 0, 10)
	for index := 0; index < 10; index++ {
		state := joinOrderDPState{
			rows: uint64(index + 1),
			work: uint64(index + 1),
			order: []int{index},
			feedbackApplied: true,
		}
		candidates = append(candidates, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
	}
	kept := retainJoinOrderDPFrontierRanked(candidates, 4, true)
	if len(kept) != 4 {
		t.Fatalf("retained %d states, want 4", len(kept))
	}
	for signature, state := range kept {
		if !state.feedbackApplied {
			t.Fatalf("invented unmodified baseline state %q", signature)
		}
	}
}

func TestJoinOrderFrontierBaselineReservationDuplicateSignatureKeepsBestRepresentative(t *testing.T) {
	poor := joinOrderDPState{rows: 100, work: 900, order: []int{1}, feedbackApplied: false}
	better := poor
	better.work = 100
	signature := joinOrderStateSignature(poor)
	if joinOrderStateSignature(better) != signature {
		t.Fatal("fixture expected work to be excluded from state identity")
	}
	feedback := joinOrderDPState{rows: 50, work: 1, order: []int{2}, feedbackApplied: true}
	candidates := []joinOrderDPRankedState{
		{state: poor, signature: signature},
		{state: feedback, signature: joinOrderStateSignature(feedback)},
		{state: better, signature: signature},
	}
	kept := retainJoinOrderDPFrontierRanked(candidates, 1, true)
	state, exists := kept[signature]
	if !exists {
		t.Fatalf("baseline representative %q not retained", signature)
	}
	if state.work != better.work {
		t.Fatalf("retained baseline work=%d, want better work=%d", state.work, better.work)
	}
}


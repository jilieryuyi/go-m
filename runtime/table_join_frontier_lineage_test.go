package runtime

import "testing"

func TestRetainJoinOrderDPFrontierAllFitPreservesAccuracyLineage(t *testing.T) {
	exact := joinOrderDPState{
		rows: 10, work: 10, order: []int{0, 1},
		distinct: map[string]uint64{"k": 2},
	}
	heuristic := joinOrderDPState{
		rows: 20, work: 20, order: []int{1, 0},
		distinct: map[string]uint64{"k": 3},
		heuristic: true,
	}
	for _, reserveBaseline := range []bool{false, true} {
		got := retainJoinOrderDPFrontier([]joinOrderDPState{exact, heuristic}, 2, reserveBaseline)
		exactResult, ok := got[joinOrderStateSignature(exact)]
		if !ok {
			t.Fatalf("exact candidate missing (reserveBaseline=%v): %#v", reserveBaseline, got)
		}
		if exactResult.heuristic {
			t.Fatalf("all-fit retention downgraded exact candidate (reserveBaseline=%v)", reserveBaseline)
		}
		heuristicResult, ok := got[joinOrderStateSignature(heuristic)]
		if !ok {
			t.Fatalf("heuristic candidate missing (reserveBaseline=%v): %#v", reserveBaseline, got)
		}
		if !heuristicResult.heuristic {
			t.Fatalf("all-fit retention erased existing heuristic lineage (reserveBaseline=%v)", reserveBaseline)
		}
	}
}

func TestRetainJoinOrderDPFrontierAllFitKeepsSelectedRepresentativeLineage(t *testing.T) {
	worse := joinOrderDPState{
		rows: 10, work: 20, order: []int{1, 0},
		distinct: map[string]uint64{"k": 2}, heuristic: true,
	}
	better := worse
	better.work = 10
	better.order = []int{0, 1}
	better.heuristic = false
	got := retainJoinOrderDPFrontier([]joinOrderDPState{worse, better}, 2, true)
	selected, ok := got[joinOrderStateSignature(better)]
	if !ok {
		t.Fatal("deduplicated signature missing from all-fit frontier")
	}
	if selected.work != better.work || selected.heuristic {
		t.Fatalf("all-fit deduplication did not preserve the best exact representative: got %+v, want %+v", selected, better)
	}
}

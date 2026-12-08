package runtime

import (
	"fmt"
	"math/big"
	"math/bits"
	"testing"
)

func frontierAllocationFixture() []joinOrderDPRankedState {
	type candidate struct {
		name string
		work uint64
		rows uint64
		customerNDV uint64
		regionNDV uint64
		customerMax uint64
		regionMax uint64
	}
	items := []candidate{
		{name: "baseline", work: 1, rows: 100, customerNDV: 10, regionNDV: 10, customerMax: 50, regionMax: 50},
		{name: "cheap-a", work: 2, rows: 100, customerNDV: 20, regionNDV: 20, customerMax: 40, regionMax: 40},
		{name: "cheap-b", work: 3, rows: 100, customerNDV: 30, regionNDV: 30, customerMax: 30, regionMax: 30},
		{name: "cheap-c", work: 4, rows: 100, customerNDV: 35, regionNDV: 35, customerMax: 25, regionMax: 25},
		{name: "small", work: 80, rows: 1, customerNDV: 1, regionNDV: 1, customerMax: 1, regionMax: 1},
		{name: "customer-ndv", work: 70, rows: 90, customerNDV: 100, regionNDV: 2, customerMax: 20, regionMax: 2},
		{name: "region-ndv", work: 71, rows: 90, customerNDV: 2, regionNDV: 100, customerMax: 2, regionMax: 20},
		{name: "customer-skew", work: 90, rows: 1000, customerNDV: 5, regionNDV: 5, customerMax: 1, regionMax: 100},
		{name: "region-skew", work: 91, rows: 1000, customerNDV: 5, regionNDV: 5, customerMax: 100, regionMax: 1},
	}
	out := make([]joinOrderDPRankedState, len(items))
	for i, item := range items {
		out[i] = joinOrderDPRankedState{
			state: joinOrderDPState{
				work: item.work, rows: item.rows, order: []int{i, (i + 1) % len(items)},
				distinct: map[string]uint64{"customer_id": item.customerNDV, "region_id": item.regionNDV},
				maxFrequency: map[string]uint64{"customer_id": item.customerMax, "region_id": item.regionMax},
				feedbackApplied: item.name != "baseline",
			},
			signature: item.name,
		}
	}
	return out
}

func TestJoinOrderFrontierReservationCapacityAllocationMatrix(t *testing.T) {
	candidates := frontierAllocationFixture()
	for _, capacity := range []int{2, 3, 4, 5, 6, 7, 8} {
		t.Run(fmt.Sprintf("K_%d", capacity), func(t *testing.T) {
			got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
			)
			if len(got) > capacity {
				t.Fatalf("frontier size=%d exceeds capacity=%d", len(got), capacity)
			}
			if _, exists := got["baseline"]; !exists {
				t.Fatal("baseline lineage was not retained")
			}
			if capacity >= 2 {
				if _, exists := got["small"]; !exists {
					t.Fatal("minimum-cardinality continuation was not retained")
				}
			}
			ndvKeys, skewKeys := 0, 0
			for _, signature := range []string{"customer-ndv", "region-ndv"} {
				if _, retained := got[signature]; retained {
					ndvKeys++
				}
			}
			for _, signature := range []string{"customer-skew", "region-skew"} {
				if _, retained := got[signature]; retained {
					skewKeys++
				}
			}
			t.Logf("capacity=%d retained=%d ndv_key_coverage=%d/2 skew_key_coverage=%d/2 signatures=%v",
				capacity, len(got), ndvKeys, skewKeys, frontierSignatures(got))
		})
	}
}

func TestJoinOrderFrontierReservationAllocationPermutationInvariant(t *testing.T) {
	candidates := frontierAllocationFixture()
	retain := func(input []joinOrderDPRankedState, capacity int) map[string]joinOrderDPState {
		return retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: input}, capacity, true, nil,
		)
	}
	for _, capacity := range []int{2, 3, 4, 5, 6, 7, 8} {
		want := retain(candidates, capacity)
		for shift := 1; shift < len(candidates); shift++ {
			permuted := append(append([]joinOrderDPRankedState(nil), candidates[shift:]...), candidates[:shift]...)
			got := retain(permuted, capacity)
			if len(got) != len(want) {
				t.Fatalf("capacity %d shift %d changed frontier size: got %d want %d", capacity, shift, len(got), len(want))
			}
			for signature, expected := range want {
				actual, exists := got[signature]
				if !exists || actual.work != expected.work || actual.rows != expected.rows ||
					compareJoinOrderRelationOrder(actual.order, expected.order) != 0 {
					t.Fatalf("capacity %d shift %d changed representative %q", capacity, shift, signature)
				}
			}
		}
	}
}

func BenchmarkJoinOrderFrontierReservationCapacityAllocation(b *testing.B) {
	candidates := frontierAllocationFixture()
	for _, capacity := range []int{2, 4, 8} {
		b.Run(fmt.Sprintf("K_%d", capacity), func(b *testing.B) {
			source := joinOrderFrontierCandidateSource{ranked: candidates}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(source, capacity, true, nil)
			}
		})
	}
}

type joinFrontierSignalOracle struct {
	names []string
	maskBySignature map[string]uint64
}

func buildJoinFrontierSignalOracle(candidates []joinOrderDPRankedState) joinFrontierSignalOracle {
	const (
		baselineSignal uint64 = 1 << iota
		minRowsSignal
		customerNDVSignal
		regionNDVSignal
		customerSkewSignal
		regionSkewSignal
	)
	winners := make(map[uint64]joinOrderDPRankedState)
	better := func(left, right joinOrderDPRankedState) bool {
		if left.state.work != right.state.work {
			return left.state.work < right.state.work
		}
		return left.signature < right.signature
	}

	var baseline, smallest joinOrderDPRankedState
	hasBaseline, hasSmallest := false, false
	for _, candidate := range candidates {
		if !candidate.state.feedbackApplied && (!hasBaseline || better(candidate, baseline)) {
			baseline, hasBaseline = candidate, true
		}
		if !hasSmallest || candidate.state.rows < smallest.state.rows ||
			(candidate.state.rows == smallest.state.rows && better(candidate, smallest)) {
			smallest, hasSmallest = candidate, true
		}
	}
	if hasBaseline { winners[baselineSignal] = baseline }
	if hasSmallest { winners[minRowsSignal] = smallest }

	for _, key := range []struct {
		name string
		signal uint64
	}{{"customer_id", customerNDVSignal}, {"region_id", regionNDVSignal}} {
		var best joinOrderDPRankedState
		found := false
		for _, candidate := range candidates {
			ndv := candidate.state.distinct[key.name]
			if ndv == 0 { continue }
			if !found || ndv > best.state.distinct[key.name] ||
				(ndv == best.state.distinct[key.name] && better(candidate, best)) {
				best, found = candidate, true
			}
		}
		if found { winners[key.signal] = best }
	}

	for _, key := range []struct {
		name string
		signal uint64
	}{{"customer_id", customerSkewSignal}, {"region_id", regionSkewSignal}} {
		var best joinOrderDPRankedState
		found := false
		for _, candidate := range candidates {
			frequency := candidate.state.maxFrequency[key.name]
			ndv, rows := candidate.state.distinct[key.name], candidate.state.rows
			if frequency == 0 || ndv == 0 || rows == 0 { continue }
			if !found {
				best, found = candidate, true
				continue
			}
			left := new(big.Int).Mul(new(big.Int).SetUint64(frequency), new(big.Int).SetUint64(ndv))
			left.Mul(left, new(big.Int).SetUint64(best.state.rows))
			right := new(big.Int).Mul(new(big.Int).SetUint64(best.state.maxFrequency[key.name]), new(big.Int).SetUint64(best.state.distinct[key.name]))
			right.Mul(right, new(big.Int).SetUint64(rows))
			if left.Cmp(right) < 0 || (left.Cmp(right) == 0 && better(candidate, best)) {
				best = candidate
			}
		}
		if found { winners[key.signal] = best }
	}

	maskBySignature := make(map[string]uint64, len(candidates))
	for signal, winner := range winners {
		maskBySignature[winner.signature] |= signal
	}
	names := []string{"baseline", "minimum_rows", "customer_max_ndv", "region_max_ndv", "customer_min_skew", "region_min_skew"}
	return joinFrontierSignalOracle{names: names, maskBySignature: maskBySignature}
}

func exhaustiveJoinFrontierSignalSelection(candidates []joinOrderDPRankedState, capacity int, oracle joinFrontierSignalOracle) ([]string, uint64) {
	if capacity > len(candidates) { capacity = len(candidates) }
	bestCoverage := -1
	bestWork := ^uint64(0)
	var best []string
	var visit func(start, remaining int, chosen []string, mask uint64, work uint64)
	visit = func(start, remaining int, chosen []string, mask uint64, work uint64) {
		if remaining == 0 {
			baselineRetained := false
			for _, signature := range chosen {
				if signature == "baseline" {
					baselineRetained = true
					break
				}
			}
			if !baselineRetained {
				return
			}
			coverage := bits.OnesCount64(mask)
			if coverage > bestCoverage || (coverage == bestCoverage && work < bestWork) {
				bestCoverage, bestWork = coverage, work
				best = append(best[:0], chosen...)
			}
			return
		}
		for i := start; i <= len(candidates)-remaining; i++ {
			candidate := candidates[i]
			nextMask := mask | oracle.maskBySignature[candidate.signature]
			visit(i+1, remaining-1, append(chosen, candidate.signature), nextMask, work + candidate.state.work)
		}
	}
	visit(0, capacity, nil, 0, 0)
	var mask uint64
	for _, signature := range best { mask |= oracle.maskBySignature[signature] }
	return best, mask
}

func TestJoinOrderFrontierSignalAllocationAgainstExhaustiveOracle(t *testing.T) {
	candidates := frontierAllocationFixture()
	oracle := buildJoinFrontierSignalOracle(candidates)
	for _, capacity := range []int{2, 3, 4, 5, 6, 7, 8} {
		actual := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: candidates}, capacity, true, nil,
		)
		if len(actual) != capacity {
			t.Fatalf("capacity %d retained %d candidates", capacity, len(actual))
		}
		if _, exists := actual["baseline"]; !exists {
			t.Fatalf("capacity %d omitted required baseline lineage", capacity)
		}
		var actualMask uint64
		var actualWork uint64
		for signature, state := range actual {
			actualMask |= oracle.maskBySignature[signature]
			actualWork += state.work
		}
		optimalSet, optimalMask := exhaustiveJoinFrontierSignalSelection(candidates, capacity, oracle)
		var optimalWork uint64
		for _, signature := range optimalSet {
			for _, candidate := range candidates {
				if candidate.signature == signature {
					optimalWork += candidate.state.work
					break
				}
			}
		}
		actualCoverage := bits.OnesCount64(actualMask)
		optimalCoverage := bits.OnesCount64(optimalMask)
		if actualCoverage > optimalCoverage {
			t.Fatalf("capacity %d production coverage=%d exceeds oracle=%d", capacity, actualCoverage, optimalCoverage)
		}
		if actualCoverage == optimalCoverage && actualWork < optimalWork {
			t.Fatalf("capacity %d production work=%d beats exhaustive oracle=%d", capacity, actualWork, optimalWork)
		}
		t.Logf("capacity=%d actual_coverage=%d/%d oracle_coverage=%d/%d coverage_regret=%d actual_work=%d oracle_work=%d work_regret=%d actual=%v oracle=%v",
			capacity, actualCoverage, len(oracle.names), optimalCoverage, len(oracle.names),
			optimalCoverage-actualCoverage, actualWork, optimalWork, actualWork-optimalWork,
			frontierSignatures(actual), optimalSet)
	}
}

func TestJoinOrderFrontierSignalOracleIsPermutationInvariant(t *testing.T) {
	candidates := frontierAllocationFixture()
	want := buildJoinFrontierSignalOracle(candidates)
	for shift := 1; shift < len(candidates); shift++ {
		permuted := append(append([]joinOrderDPRankedState(nil), candidates[shift:]...), candidates[:shift]...)
		got := buildJoinFrontierSignalOracle(permuted)
		if len(got.maskBySignature) != len(want.maskBySignature) {
			t.Fatalf("shift %d changed signal winner count", shift)
		}
		for signature, mask := range want.maskBySignature {
			if got.maskBySignature[signature] != mask {
				t.Fatalf("shift %d changed signal mask for %q: got %b want %b", shift, signature, got.maskBySignature[signature], mask)
			}
		}
	}
}


func TestJoinOrderFrontierReservesStrongestConfidenceLineage(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 100, feedbackApplied: false, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-a", state: joinOrderDPState{work: 2, rows: 100, feedbackApplied: true, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "cheap-b", state: joinOrderDPState{work: 3, rows: 100, feedbackApplied: true, confidenceLineage: 3, order: []int{2, 3}}},
		{signature: "exact", state: joinOrderDPState{work: 90, rows: 500, feedbackApplied: true, confidenceLineage: 0, order: []int{3, 4}}},
		{signature: "mixed", state: joinOrderDPState{work: 80, rows: 400, feedbackApplied: true, confidenceLineage: 1, order: []int{4, 5}}},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 3, true, nil,
	)
	if len(got) != 3 {
		t.Fatalf("retained %d candidates, want capacity 3", len(got))
	}
	if _, ok := got["baseline"]; !ok {
		t.Fatal("baseline candidate was not retained")
	}
	if _, ok := got["exact"]; !ok {
		t.Fatalf("strongest-confidence candidate was not retained: %v", frontierSignatures(got))
	}
}

func TestJoinOrderFrontierConfidenceReservationPermutationInvariant(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 100, feedbackApplied: false, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-a", state: joinOrderDPState{work: 2, rows: 100, feedbackApplied: true, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "cheap-b", state: joinOrderDPState{work: 3, rows: 100, feedbackApplied: true, confidenceLineage: 3, order: []int{2, 3}}},
		{signature: "exact", state: joinOrderDPState{work: 90, rows: 500, feedbackApplied: true, confidenceLineage: 0, order: []int{3, 4}}},
		{signature: "mixed", state: joinOrderDPState{work: 80, rows: 400, feedbackApplied: true, confidenceLineage: 1, order: []int{4, 5}}},
	}
	retain := func(input []joinOrderDPRankedState) map[string]joinOrderDPState {
		return retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{ranked: input}, 3, true, nil,
		)
	}
	want := retain(candidates)
	for shift := 1; shift < len(candidates); shift++ {
		permuted := append(append([]joinOrderDPRankedState(nil), candidates[shift:]...), candidates[:shift]...)
		got := retain(permuted)
		if len(got) != len(want) {
			t.Fatalf("shift %d changed retained size: got %d want %d", shift, len(got), len(want))
		}
		for signature := range want {
			if _, ok := got[signature]; !ok {
				t.Fatalf("shift %d changed retained set; missing %q", shift, signature)
			}
		}
	}
}


func TestJoinOrderFrontierConfidenceReservationSurvivesTightCapacity(t *testing.T) {
	candidates := []joinOrderDPRankedState{
		{signature: "baseline", state: joinOrderDPState{work: 1, rows: 1000, feedbackApplied: false, confidenceLineage: 7, order: []int{0, 1}}},
		{signature: "cheap-small", state: joinOrderDPState{work: 2, rows: 1, feedbackApplied: true, confidenceLineage: 7, order: []int{1, 2}}},
		{signature: "cheap", state: joinOrderDPState{work: 3, rows: 100, feedbackApplied: true, confidenceLineage: 3, order: []int{2, 3}}},
		{signature: "exact", state: joinOrderDPState{work: 90, rows: 500, feedbackApplied: true, confidenceLineage: 0, order: []int{3, 4}}},
	}
	got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{ranked: candidates}, 2, true, nil,
	)
	if len(got) != 2 {
		t.Fatalf("retained %d candidates, want capacity 2", len(got))
	}
	if _, ok := got["baseline"]; !ok {
		t.Fatal("baseline lineage was not retained at tight capacity")
	}
	if _, ok := got["exact"]; !ok {
		t.Fatalf("strongest-confidence candidate was crowded out at tight capacity: %v", frontierSignatures(got))
	}
}

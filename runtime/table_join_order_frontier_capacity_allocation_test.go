package runtime

import (
	"fmt"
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
			for _, key := range []string{"customer_id", "region_id"} {
				if signature, exists := map[string]string{
					"customer_id": "customer-ndv",
					"region_id": "region-ndv",
				}[key]; exists {
					if _, retained := got[signature]; retained {
						ndvKeys++
					}
				}
				if signature, exists := map[string]string{
					"customer_id": "customer-skew",
					"region_id": "region-skew",
				}[key]; exists {
					if _, retained := got[signature]; retained {
						skewKeys++
					}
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

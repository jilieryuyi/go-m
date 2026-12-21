package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// Synthetic precomputed signatures isolate winner-signature de-duplication
// from canonical state encoding. This is intentionally adversarial: distinct
// states may share a label so the collector must preserve the same
// representative and reservation order as the independent linear oracle.
func TestJoinOrderReservationPrecomputedSignatureSpreadMatchesReference(t *testing.T) {
	const candidateCount = 128
	for _, keyCount := range []int{8, 32} {
		states := joinOrderFrontierReservationPartialOverlapStates(candidateCount, keyCount)
		for _, spread := range []int{4, 16, 64} {
			ranked := make([]joinOrderDPRankedState, len(states))
			for index, state := range states {
				ranked[index] = joinOrderDPRankedState{
					signature: fmt.Sprintf("synthetic-signature-%03d", index%spread),
					state: state,
				}
			}
			for _, capacity := range []int{16, 64} {
				for _, reserveBaseline := range []bool{false, true} {
					want := referenceJoinOrderReservation(ranked, capacity, reserveBaseline, nil)
					got := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						joinOrderFrontierCandidateSource{ranked: ranked},
						capacity, reserveBaseline, nil,
					)
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("keys=%d signatureSpread=%d capacity=%d baseline=%t: optimized result differs from reference",
							keyCount, spread, capacity, reserveBaseline)
					}
				}
			}
		}
	}
}

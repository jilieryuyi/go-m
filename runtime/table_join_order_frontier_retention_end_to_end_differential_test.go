package runtime

import (
	"reflect"
	"testing"
)

// TestJoinOrderFrontierRetentionEndToEndReferenceMatrix checks the complete
// generated-retention path against the linear reservation oracle. Unlike the
// isolated signature tests, these fixtures carry NDV, skew, value-frequency,
// feedback, and confidence-lineage evidence through Top-K and eviction.
func TestJoinOrderFrontierRetentionEndToEndReferenceMatrix(t *testing.T) {
	for _, limit := range []int{8, 16, 32, 64} {
		for _, multiplier := range []int{2, 4, 8} {
			states := joinOrderFrontierRetentionBenchmarkStates(limit, multiplier)
			ranked := make([]joinOrderDPRankedState, len(states))
			for index, state := range states {
				ranked[index] = joinOrderDPRankedState{
					state: state,
					signature: joinOrderStateSignature(state),
				}
			}
			for _, reserveBaseline := range []bool{false, true} {
				want := referenceJoinOrderReservation(ranked, limit, reserveBaseline, nil)
				cached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{
						states: states,
						workspace: new(joinOrderSignatureWorkspace),
					},
					limit, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(cached, want) {
					t.Fatalf("limit=%d candidates=%d baseline=%t: cached end-to-end retention differs from reference",
						limit, len(states), reserveBaseline)
				}

				uncached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					joinOrderFrontierCandidateSource{states: states},
					limit, reserveBaseline, nil,
				)
				if !reflect.DeepEqual(uncached, want) {
					t.Fatalf("limit=%d candidates=%d baseline=%t: workspace-free end-to-end retention differs from reference",
						limit, len(states), reserveBaseline)
				}
			}
		}
	}
}

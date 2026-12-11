package runtime

import (
	"fmt"
	"testing"
)

func joinOrderFrontierRetentionBenchmarkStates(limit, multiplier int) []joinOrderDPState {
	count := limit * multiplier
	states := make([]joinOrderDPState, count)
	for index := range states {
		key := fmt.Sprintf("join-key-%03d", index%max(1, limit/4))
		ndv := uint64((index*37)%count + 1)
		rows := uint64(count*10 + index + 1)
		frequency := uint64((index*19)%int(rows) + 1)
		states[index] = joinOrderDPState{
			work: uint64((index * 7919) % (count*3 + 1)),
			rows: rows,
			order: []int{index % 31, (index * 7) % 37},
			distinct: map[string]uint64{key: ndv},
			maxFrequency: map[string]uint64{key: frequency},
			valueFrequency: map[string]map[string]uint64{
				key: {fmt.Sprintf("value-%d", index%7): frequency},
			},
			feedbackApplied: index%5 != 0,
			confidenceLineage: uint16(index % 16),
		}
	}
	return states
}

// BenchmarkJoinOrderFrontierRetentionEndToEnd measures the production
// retention pipeline, including signature generation, Top-K selection,
// reservation winner discovery, and the adaptive eviction strategy.
func BenchmarkJoinOrderFrontierRetentionEndToEnd(b *testing.B) {
	for _, limit := range []int{16, 32, 64, 128} {
		for _, multiplier := range []int{2, 4, 8} {
			states := joinOrderFrontierRetentionBenchmarkStates(limit, multiplier)
			for _, reserveBaseline := range []bool{false, true} {
				name := fmt.Sprintf("limit-%d/candidates-%d/baseline-%t",
					limit, len(states), reserveBaseline)
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						source := joinOrderFrontierCandidateSource{
							states: states,
							workspace: new(joinOrderSignatureWorkspace),
						}
						kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, limit, reserveBaseline, nil,
						)
						if len(kept) > limit {
							b.Fatalf("retained %d states, limit is %d", len(kept), limit)
						}
					}
				})
			}
		}
	}
}

func TestJoinOrderFrontierRetentionEndToEndBenchmarkFixtures(t *testing.T) {
	for _, limit := range []int{16, 32, 64, 128} {
		for _, multiplier := range []int{2, 4, 8} {
			states := joinOrderFrontierRetentionBenchmarkStates(limit, multiplier)
			for _, reserveBaseline := range []bool{false, true} {
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: new(joinOrderSignatureWorkspace),
				}
				kept := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
					source, limit, reserveBaseline, nil,
				)
				if len(kept) > limit {
					t.Fatalf("limit=%d multiplier=%d baseline=%t: retained %d",
						limit, multiplier, reserveBaseline, len(kept))
				}
				if reserveBaseline {
					var baseline joinOrderDPRankedState
					hasBaseline := false
					for _, state := range states {
						if state.feedbackApplied {
							continue
						}
						candidate := joinOrderDPRankedState{
							state: state,
							signature: joinOrderStateSignature(state),
						}
						if !hasBaseline || compareJoinOrderDPRankedState(candidate, baseline, nil) < 0 {
							baseline = candidate
							hasBaseline = true
						}
					}
					if hasBaseline {
						if _, exists := kept[baseline.signature]; !exists {
							t.Fatalf("limit=%d multiplier=%d: best baseline candidate %q missing",
								limit, multiplier, baseline.signature)
						}
					}
				}
			}
		}
	}
}

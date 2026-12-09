package runtime

import (
	"fmt"
	"testing"
)

var joinOrderFrontierWorkspaceBenchmarkSink map[string]joinOrderDPState

func joinOrderFrontierWorkspaceBenchmarkStates(count, distinct int) []joinOrderDPState {
	if distinct < 1 {
		distinct = 1
	}
	states := make([]joinOrderDPState, count)
	for i := range states {
		rows := uint64(1000 + (i*7919)%100000)
		states[i] = joinOrderDPState{
			rows: rows,
			work: uint64((i*104729)%1000003 + 1),
			order: []int{i % 16, (i * 7) % 16, (i * 11) % 16},
			distinct: map[string]uint64{
				"customer": uint64(1 + (i*37)%997),
				"region": uint64(1 + (i*13)%113),
			},
			maxFrequency: map[string]uint64{
				"customer": uint64(1 + (i*17)%int(rows)),
				"region": uint64(1 + (i*5)%int(rows)),
			},
		}
		// Repeated signatures model duplicate-heavy frontiers while retaining
		// varying cost/order data for the winner-selection path.
		if i >= distinct {
			states[i].distinct["customer"] = states[i%distinct].distinct["customer"]
			states[i].distinct["region"] = states[i%distinct].distinct["region"]
		}
	}
	return states
}

// BenchmarkJoinOrderFrontierWorkspaceReuse isolates the signature-workspace
// lifecycle. Fixture construction is outside the timed region; the same
// production retention entry point is used for all three modes.
func BenchmarkJoinOrderFrontierWorkspaceReuse(b *testing.B) {
	for _, count := range []int{256, 1024, 4096} {
		for _, uniquePercent := range []int{100, 25} {
			states := joinOrderFrontierWorkspaceBenchmarkStates(count, count*uniquePercent/100)
			for _, reserveBaseline := range []bool{false, true} {
				for _, mode := range []string{"reused", "fresh", "none"} {
					name := fmt.Sprintf("states_%04d/unique_%d_pct/baseline_%t/%s",
						count, uniquePercent, reserveBaseline, mode)
					b.Run(name, func(b *testing.B) {
						workspace := new(joinOrderSignatureWorkspace)
						source := joinOrderFrontierCandidateSource{states: states}
						if mode != "none" {
							source.workspace = workspace
						}
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							if mode == "fresh" {
								source.workspace = new(joinOrderSignatureWorkspace)
							}
							joinOrderFrontierWorkspaceBenchmarkSink =
								retainJoinOrderDPFrontierGeneratedWithStableRank(source, 64, reserveBaseline, nil)
						}
					})
				}
			}
		}
	}
}

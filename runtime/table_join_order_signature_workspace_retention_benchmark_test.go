package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureWorkspaceCardinalityBenchmarkSink string

// BenchmarkJoinOrderSignatureWorkspaceRetention measures the trade-off
// between retaining common-case scratch buffers and releasing oversized
// buffers after a wide statistics state. State construction is excluded.
func BenchmarkJoinOrderSignatureWorkspaceRetentionByCardinality(b *testing.B) {
	for _, cardinality := range []int{128, 1024, 4096, 8192} {
		state := joinOrderDPState{
			rows: uint64(cardinality * 4),
			distinct: make(map[string]uint64, cardinality),
			valueFrequency: map[string]map[string]uint64{
				"customer": make(map[string]uint64, cardinality),
			},
		}
		for i := 0; i < cardinality; i++ {
			key := fmt.Sprintf("join-key-%05d", i)
			state.distinct[key] = uint64(i + 1)
			state.valueFrequency["customer"][fmt.Sprintf("value-%05d", i)] = uint64(i + 1)
		}

		b.Run(fmt.Sprintf("entries_%05d/reused_workspace", cardinality), func(b *testing.B) {
			workspace := new(joinOrderSignatureWorkspace)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderSignatureWorkspaceCardinalityBenchmarkSink = workspace.signature(state)
			}
		})
		b.Run(fmt.Sprintf("entries_%05d/fresh_workspace", cardinality), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderSignatureWorkspaceCardinalityBenchmarkSink = joinOrderStateSignature(state)
			}
		})
	}
}

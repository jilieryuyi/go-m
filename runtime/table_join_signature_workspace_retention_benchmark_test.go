package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureWorkspaceBenchmarkSink string

func makeJoinOrderSignatureWorkspaceBenchmarkState(keyCount, bucketCount int) joinOrderDPState {
	state := joinOrderDPState{
		rows: uint64(keyCount * 100),
		distinct: make(map[string]uint64, keyCount),
		maxFrequency: make(map[string]uint64, keyCount),
		valueFrequency: make(map[string]map[string]uint64, keyCount),
	}
	for i := 0; i < keyCount; i++ {
		key := fmt.Sprintf("key-%05d", i)
		state.distinct[key] = uint64(i + 1)
		state.maxFrequency[key] = uint64(i + 2)
		buckets := make(map[string]uint64, bucketCount)
		for j := 0; j < bucketCount; j++ {
			buckets[fmt.Sprintf("value-%05d", j)] = uint64(j + 1)
		}
		state.valueFrequency[key] = buckets
	}
	return state
}

// BenchmarkJoinOrderSignatureWorkspaceRetention compares a reusable scratch
// workspace with a fresh workspace for small, threshold-sized, and oversized
// statistics shapes. State construction is excluded from the timed region.
func BenchmarkJoinOrderSignatureWorkspaceRetention(b *testing.B) {
	for _, shape := range []struct {
		name string
		keys int
		buckets int
	}{
		{name: "small", keys: 32, buckets: 8},
		{name: "near_retention_limit", keys: joinOrderSignatureWorkspaceMaxRetainedEntries, buckets: 8},
		{name: "oversized_keys_and_values", keys: joinOrderSignatureWorkspaceMaxRetainedEntries + 1, buckets: joinOrderSignatureWorkspaceMaxRetainedEntries + 1},
	} {
		state := makeJoinOrderSignatureWorkspaceBenchmarkState(shape.keys, shape.buckets)
		b.Run(shape.name+"/reused", func(b *testing.B) {
			workspace := new(joinOrderSignatureWorkspace)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderSignatureWorkspaceBenchmarkSink = workspace.signature(state)
			}
		})
		b.Run(shape.name+"/fresh", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderSignatureWorkspaceBenchmarkSink = new(joinOrderSignatureWorkspace).signature(state)
			}
		})
	}
}

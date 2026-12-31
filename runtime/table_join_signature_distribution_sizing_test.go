package runtime

import (
	"fmt"
	"testing"
)

func TestJoinOrderSignatureWorkspaceFindsLargestDistributionDuringSizing(t *testing.T) {
	const largestBucketCount = 37
	state := joinOrderDPState{
		rows: 9000,
		valueFrequency: map[string]map[string]uint64{
			"singleton": {"only": 1},
			"small":     {"a": 2, "b": 3},
			"largest":   make(map[string]uint64, largestBucketCount),
		},
	}
	for i := 0; i < largestBucketCount; i++ {
		state.valueFrequency["largest"][fmt.Sprintf("value-%02d", i)] = uint64(i + 1)
	}

	workspace := new(joinOrderSignatureWorkspace)
	got := workspace.signature(state)
	want := joinOrderStateSignature(state)
	if got != want {
		t.Fatal("combined sizing traversal changed signature encoding")
	}
	if cap(workspace.values) != largestBucketCount {
		t.Fatalf("value scratch capacity = %d, want largest distribution size %d",
			cap(workspace.values), largestBucketCount)
	}

	// Reuse with a smaller shape to ensure the maximum from the previous
	// invocation does not leak into the next invocation's scratch length.
	small := joinOrderDPState{
		rows: 12,
		valueFrequency: map[string]map[string]uint64{
			"two": {"x": 1, "y": 2},
		},
	}
	if got, want := workspace.signature(small), joinOrderStateSignature(small); got != want {
		t.Fatal("workspace reuse after mixed distribution sizes changed signature")
	}
	if len(workspace.values) != 0 {
		t.Fatalf("value scratch was not reset: len=%d", len(workspace.values))
	}
}


func BenchmarkJoinOrderSignatureDistributionSizing(b *testing.B) {
	for _, shape := range []struct {
		name string
		distributions int
		buckets int
	}{
		{name: "single_small", distributions: 1, buckets: 4},
		{name: "many_small", distributions: 32, buckets: 4},
		{name: "many_medium", distributions: 32, buckets: 64},
		{name: "many_wide", distributions: 32, buckets: 512},
	} {
		state := joinOrderDPState{
			rows: 100000,
			valueFrequency: make(map[string]map[string]uint64, shape.distributions),
		}
		for i := 0; i < shape.distributions; i++ {
			key := fmt.Sprintf("distribution-%02d", i)
			buckets := make(map[string]uint64, shape.buckets)
			for j := 0; j < shape.buckets; j++ {
				buckets[fmt.Sprintf("value-%04d", j)] = uint64(j + 1)
			}
			state.valueFrequency[key] = buckets
		}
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
				joinOrderSignatureWorkspaceBenchmarkSink = joinOrderStateSignature(state)
			}
		})
	}
}

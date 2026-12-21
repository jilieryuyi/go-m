package runtime

import (
	"fmt"
	"testing"
)

var joinOrderSignatureWorkspaceShapeBenchmarkSink string

func makeJoinOrderSignatureWorkspaceShapeState(keyCount, distributionCount, bucketCount int) joinOrderDPState {
	state := joinOrderDPState{
		rows: uint64(1 + keyCount*bucketCount),
		distinct: make(map[string]uint64, keyCount),
		maxFrequency: make(map[string]uint64, keyCount+distributionCount),
		valueFrequency: make(map[string]map[string]uint64, distributionCount),
	}
	for index := 0; index < keyCount; index++ {
		key := fmt.Sprintf("stat-%04d", index)
		state.distinct[key] = uint64(index + 1)
		state.maxFrequency[key] = uint64(index + 2)
	}
	for index := 0; index < distributionCount; index++ {
		key := fmt.Sprintf("distribution-%03d", index)
		buckets := make(map[string]uint64, bucketCount)
		for bucket := 0; bucket < bucketCount; bucket++ {
			buckets[fmt.Sprintf("value-%04d", bucket)] = uint64(bucket + index + 1)
		}
		state.valueFrequency[key] = buckets
		if index%2 == 0 {
			state.maxFrequency["skew-"+key] = uint64(index + 1)
		}
	}
	return state
}

// BenchmarkJoinOrderSignatureWorkspaceShapeMatrix isolates canonical
// signature generation across empty, singleton, multi-key and multi-bucket
// statistics shapes. Fixture construction is outside the timed region.
func BenchmarkJoinOrderSignatureWorkspaceShapeMatrix(b *testing.B) {
	for _, shape := range []struct {
		name string
		keys int
		distributions int
		buckets int
	}{
		{name: "empty", keys: 0, distributions: 0, buckets: 0},
		{name: "singleton", keys: 1, distributions: 1, buckets: 1},
		{name: "small_mixed", keys: 8, distributions: 2, buckets: 4},
		{name: "wide_keys", keys: 256, distributions: 1, buckets: 8},
		{name: "wide_distributions", keys: 16, distributions: 8, buckets: 64},
	} {
		state := makeJoinOrderSignatureWorkspaceShapeState(shape.keys, shape.distributions, shape.buckets)
		for _, reuse := range []bool{false, true} {
			mode := "fresh"
			if reuse {
				mode = "reused"
			}
			b.Run(fmt.Sprintf("%s/%s", shape.name, mode), func(b *testing.B) {
				workspace := new(joinOrderSignatureWorkspace)
				b.ReportAllocs()
				b.ResetTimer()
				for index := 0; index < b.N; index++ {
					if reuse {
						joinOrderSignatureWorkspaceShapeBenchmarkSink = workspace.signature(state)
					} else {
						joinOrderSignatureWorkspaceShapeBenchmarkSink = joinOrderStateSignature(state)
					}
				}
			})
		}
	}
}

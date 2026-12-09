package runtime

import (
	"fmt"
	"math/rand"
	"testing"
)

// Reusing one workspace across unrelated DP states must be equivalent to
// encoding each state with a fresh workspace. The sequence deliberately varies
// map overlap, empty/singleton domains, bucket widths, and lineage metadata so
// stale scratch entries cannot accidentally survive a shape transition.
func TestJoinOrderSignatureWorkspaceRandomizedLifecycleMatchesFresh(t *testing.T) {
	rng := rand.New(rand.NewSource(1710))
	workspace := new(joinOrderSignatureWorkspace)

	for iteration := 0; iteration < 2048; iteration++ {
		state := joinOrderDPState{
			rows:             uint64(rng.Intn(1_000_000) + 1),
			feedbackApplied:  rng.Intn(2) == 0,
			heuristic:        rng.Intn(2) == 0,
			confidenceLineage: JoinOrderConfidence(rng.Intn(8)),
			evidenceLineage:  uint64(rng.Intn(1_000_000)),
			coverageLineage:  fmt.Sprintf("coverage-%d-%d", iteration%17, rng.Intn(31)),
		}

		distinctCount := rng.Intn(33)
		maxFrequencyCount := rng.Intn(33)
		distributionCount := rng.Intn(9)
		state.distinct = make(map[string]uint64, distinctCount)
		state.maxFrequency = make(map[string]uint64, maxFrequencyCount)
		state.valueFrequency = make(map[string]map[string]uint64, distributionCount)

		for index := 0; index < distinctCount; index++ {
			key := fmt.Sprintf("key-%02d", index)
			state.distinct[key] = uint64(rng.Intn(10_000))
		}
		for index := 0; index < maxFrequencyCount; index++ {
			key := fmt.Sprintf("key-%02d", index)
			if rng.Intn(4) == 0 {
				key = fmt.Sprintf("max-only-%02d", index)
			}
			state.maxFrequency[key] = uint64(rng.Intn(10_000))
		}
		for distribution := 0; distribution < distributionCount; distribution++ {
			key := fmt.Sprintf("distribution-%02d", distribution)
			bucketCount := rng.Intn(25)
			buckets := make(map[string]uint64, bucketCount)
			for bucket := 0; bucket < bucketCount; bucket++ {
				buckets[fmt.Sprintf("value-%02d", bucket)] = uint64(rng.Intn(10_000))
			}
			state.valueFrequency[key] = buckets
		}

		got := workspace.signature(state)
		want := joinOrderStateSignature(state)
		if got != want {
			t.Fatalf("iteration %d: reused workspace changed canonical signature", iteration)
		}
		if len(workspace.keys) != 0 || len(workspace.values) != 0 {
			t.Fatalf("iteration %d: retained scratch has non-zero length: keys=%d values=%d",
				iteration, len(workspace.keys), len(workspace.values))
		}
		if cap(workspace.keys) > joinOrderSignatureWorkspaceMaxRetainedEntries ||
			cap(workspace.values) > joinOrderSignatureWorkspaceMaxRetainedEntries {
			t.Fatalf("iteration %d: retained scratch exceeded bound: keys=%d values=%d",
				iteration, cap(workspace.keys), cap(workspace.values))
		}
	}
}

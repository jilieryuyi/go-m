package runtime

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"
)

// TestJoinOrderSignatureWorkspaceDeterministicShapeDifferential exercises one
// long-lived workspace across changing map cardinalities, overlapping key
// domains, empty keys/values, and nested histogram shapes. The fresh encoder is
// the compatibility oracle; map insertion order must not affect either path.
func TestJoinOrderSignatureWorkspaceDeterministicShapeDifferential(t *testing.T) {
	rng := rand.New(rand.NewSource(1710))
	workspace := new(joinOrderSignatureWorkspace)

	for iteration := 0; iteration < 512; iteration++ {
		keyCount := rng.Intn(96)
		distributionCount := rng.Intn(12)
		state := joinOrderDPState{
			rows: uint64(1 + rng.Intn(1_000_000)),
			work: uint64(rng.Intn(1_000_000)),
			heuristic: iteration%3 == 0,
			confidenceLineage: uint16(rng.Intn(1 << 12)),
			evidenceLineage: uint64(rng.Intn(1 << 20)),
			feedbackApplied: iteration%5 == 0,
		}
		if iteration%7 != 0 {
			state.distinct = make(map[string]uint64, keyCount)
		}
		if iteration%5 != 0 {
			state.maxFrequency = make(map[string]uint64, keyCount+distributionCount)
		}
		if iteration%4 != 0 {
			state.valueFrequency = make(map[string]map[string]uint64, distributionCount)
		}
		for index := 0; index < keyCount; index++ {
			key := fmt.Sprintf("key-%03d", rng.Intn(max(1, keyCount/2+1)))
			if index%31 == 0 {
				key = ""
			}
			if state.distinct != nil {
				state.distinct[key] = uint64(rng.Intn(1_000_000))
			}
			if state.maxFrequency != nil {
				state.maxFrequency[key] = uint64(rng.Intn(1_000_000))
			}
		}
		for distribution := 0; distribution < distributionCount && state.valueFrequency != nil; distribution++ {
			name := fmt.Sprintf("distribution-%02d", distribution)
			if distribution%9 == 0 {
				name = ""
			}
			buckets := make(map[string]uint64)
			for bucket := 0; bucket < rng.Intn(20); bucket++ {
				value := fmt.Sprintf("value-%03d", rng.Intn(24))
				if bucket%17 == 0 {
					value = ""
				}
				buckets[value] = uint64(rng.Intn(1_000_000))
			}
			state.valueFrequency[name] = buckets
		}
		if iteration%11 == 0 {
			state.order = []int{3, 1, 3, 0}
		} else {
			state.order = []int{rng.Intn(16), rng.Intn(16), rng.Intn(16)}
		}

		got := workspace.signature(state)
		want := joinOrderStateSignature(state)
		if got != want {
			t.Fatalf("iteration %d: reused workspace signature differs from fresh encoder", iteration)
		}

		// Rebuild logically identical maps in reverse insertion order. This
		// catches accidental dependence on map traversal or stale scratch data.
		reversed := joinOrderDPState{
			rows: state.rows, work: state.work, heuristic: state.heuristic,
			confidenceLineage: state.confidenceLineage,
			evidenceLineage: state.evidenceLineage,
			feedbackApplied: state.feedbackApplied,
			order: append([]int(nil), state.order...),
		}
		if state.distinct != nil {
			reversed.distinct = make(map[string]uint64, len(state.distinct))
			keys := make([]string, 0, len(state.distinct))
			for key := range state.distinct { keys = append(keys, key) }
			sort.Strings(keys)
			for index := len(keys)-1; index >= 0; index-- {
				key := keys[index]
				reversed.distinct[key] = state.distinct[key]
			}
		}
		if state.maxFrequency != nil {
			reversed.maxFrequency = make(map[string]uint64, len(state.maxFrequency))
			keys := make([]string, 0, len(state.maxFrequency))
			for key := range state.maxFrequency { keys = append(keys, key) }
			sort.Strings(keys)
			for index := len(keys)-1; index >= 0; index-- {
				key := keys[index]
				reversed.maxFrequency[key] = state.maxFrequency[key]
			}
		}
		if state.valueFrequency != nil {
			reversed.valueFrequency = make(map[string]map[string]uint64, len(state.valueFrequency))
			names := make([]string, 0, len(state.valueFrequency))
			for name := range state.valueFrequency { names = append(names, name) }
			sort.Strings(names)
			for index := len(names)-1; index >= 0; index-- {
				name := names[index]
				source := state.valueFrequency[name]
				buckets := make(map[string]uint64, len(source))
				values := make([]string, 0, len(source))
				for value := range source { values = append(values, value) }
				sort.Strings(values)
				for valueIndex := len(values)-1; valueIndex >= 0; valueIndex-- {
					value := values[valueIndex]
					buckets[value] = source[value]
				}
				reversed.valueFrequency[name] = buckets
			}
		}
		if got, want := workspace.signature(reversed), joinOrderStateSignature(reversed); got != want {
			t.Fatalf("iteration %d: reversed insertion order changed the signature", iteration)
		}
	}
}

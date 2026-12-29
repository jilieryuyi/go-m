package runtime

import (
	"fmt"
	"strings"
	"testing"
)

func TestJoinOrderSignatureWorkspaceMatchesFreshForCompleteState(t *testing.T) {
	makeState := func(reverse bool) joinOrderDPState {
		state := joinOrderDPState{
			rows: 987654,
			work: 1234567,
			heuristic: true,
			confidenceLineage: 0x1234,
			evidenceLineage: 0x123456789,
			coverageLineage: "coverage-lineage",
			feedbackApplied: true,
			order: []int{4, 1, 7, 2},
			distinct: make(map[string]uint64),
			maxFrequency: make(map[string]uint64),
			valueFrequency: make(map[string]map[string]uint64),
		}
		keys := []string{"customer", "region", "product"}
		values := []string{"north", "south", "west"}
		for i := range keys {
			index := i
			if reverse {
				index = len(keys) - 1 - i
			}
			key := keys[index]
			state.distinct[key] = uint64(100 + index)
			state.maxFrequency[key] = uint64(1 + index)
			state.valueFrequency[key] = map[string]uint64{
				values[index]: uint64(10 + index),
				"other": uint64(20 + index),
			}
		}
		return state
	}

	reused := new(joinOrderSignatureWorkspace)
	first := reused.signature(makeState(false))
	second := reused.signature(makeState(true))
	fresh := joinOrderStateSignature(makeState(false))
	if first != second {
		t.Fatalf("signature depends on map insertion order:\nfirst=%q\nsecond=%q", first, second)
	}
	if first != fresh {
		t.Fatalf("reused workspace differs from fresh signature:\nreused=%q\nfresh=%q", first, fresh)
	}

	changed := makeState(false)
	changed.valueFrequency["customer"]["north"]++
	if got, want := reused.signature(changed), joinOrderStateSignature(changed); got != want {
		t.Fatalf("nested distribution mutation produced a stale signature:\ngot=%q\nwant=%q", got, want)
	}
}

func TestJoinOrderFrontierSourceSignatureCacheIsLazyPerCandidate(t *testing.T) {
	states := []joinOrderDPState{
		{rows: 10, work: 1, order: []int{0}, distinct: map[string]uint64{"a": 3}},
		{rows: 20, work: 2, order: []int{1}, distinct: map[string]uint64{"b": 4}},
		{rows: 30, work: 3, order: []int{2}, distinct: map[string]uint64{"c": 5}},
	}
	source := joinOrderFrontierCandidateSource{
		states: states,
		workspace: new(joinOrderSignatureWorkspace),
	}
	if source.signatureCache != nil {
		t.Fatal("signature cache must be absent before explicit preparation")
	}
	source.prepareSignatureCache()
	if len(source.signatureCache) != len(states) {
		t.Fatalf("prepared cache length=%d, want %d", len(source.signatureCache), len(states))
	}
	for index, signature := range source.signatureCache {
		if signature != "" {
			t.Fatalf("cache entry %d was eagerly populated: %q", index, signature)
		}
	}

	first := source.at(1)
	if first.signature == "" {
		t.Fatal("accessed candidate has an empty signature")
	}
	if source.signatureCache[1] != first.signature {
		t.Fatal("accessed candidate signature was not cached")
	}
	if source.signatureCache[0] != "" || source.signatureCache[2] != "" {
		t.Fatal("accessing one candidate populated unrelated cache entries")
	}
	again := source.at(1)
	if again.signature != first.signature {
		t.Fatalf("cached signature changed: %q != %q", again.signature, first.signature)
	}
}


// TestJoinOrderFrontierSignatureCacheRetainsBoundedBytes verifies that the
// multi-pass candidate cache does not retain arbitrarily large encoded states.
func TestJoinOrderFrontierSignatureCacheRetainsBoundedBytes(t *testing.T) {
	large := joinOrderDPState{
		rows: 1,
		coverageLineage: strings.Repeat("x", joinOrderFrontierSignatureCacheMaxBytes),
	}
	small := joinOrderDPState{rows: 2, coverageLineage: "small"}
	source := joinOrderFrontierCandidateSource{
		states: []joinOrderDPState{large, small},
		workspace: new(joinOrderSignatureWorkspace),
	}
	source.prepareSignatureCache()

	first := source.at(0)
	if first.signature == "" {
		t.Fatal("large candidate signature is empty")
	}
	if source.signatureCache[0] != "" || source.signatureCacheBytes != 0 {
		t.Fatalf("oversized signature was retained: bytes=%d", source.signatureCacheBytes)
	}

	second := source.at(1)
	if second.signature == "" {
		t.Fatal("small candidate signature is empty")
	}
	if source.signatureCache[1] != second.signature {
		t.Fatal("small signature was not retained after oversized candidate")
	}
	if source.signatureCacheBytes != len(second.signature) {
		t.Fatalf("retained bytes=%d, want %d", source.signatureCacheBytes, len(second.signature))
	}
	if source.signatureCacheBytes > joinOrderFrontierSignatureCacheMaxBytes {
		t.Fatalf("cache exceeded byte budget: %d", source.signatureCacheBytes)
	}
}


// TestJoinOrderFrontierSignatureCacheBoundsIndexEntries verifies that the
// optional per-candidate index is never allocated above its independent
// entry ceiling, and that declining the cache preserves canonical signatures.
func TestJoinOrderFrontierSignatureCacheBoundsIndexEntries(t *testing.T) {
	for _, count := range []int{
		joinOrderFrontierSignatureCacheMaxEntries - 1,
		joinOrderFrontierSignatureCacheMaxEntries,
		joinOrderFrontierSignatureCacheMaxEntries + 1,
	} {
		t.Run(fmt.Sprintf("candidates_%d", count), func(t *testing.T) {
			states := make([]joinOrderDPState, count)
			for index := range states {
				states[index] = joinOrderDPState{
					rows: uint64(index + 1),
					work: uint64(index*3 + 7),
					order: []int{index % 19, index % 7},
				}
			}
			source := joinOrderFrontierCandidateSource{
				states: states,
				workspace: new(joinOrderSignatureWorkspace),
			}
			source.prepareSignatureCache()

			wantCache := count <= joinOrderFrontierSignatureCacheMaxEntries
			if gotCache := source.signatureCache != nil; gotCache != wantCache {
				t.Fatalf("cache allocated=%v, want %v", gotCache, wantCache)
			}
			if wantCache && len(source.signatureCache) != count {
				t.Fatalf("cache entries=%d, want %d", len(source.signatureCache), count)
			}
			if !wantCache && source.signatureCache != nil {
				t.Fatal("oversized source retained a per-candidate cache index")
			}

			for _, index := range []int{0, count / 2, count - 1} {
				got := source.at(index).signature
				want := joinOrderStateSignature(states[index])
				if got != want {
					t.Fatalf("candidate %d signature differs: got %q, want %q", index, got, want)
				}
			}
		})
	}
}

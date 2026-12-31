package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

// The signature workspace is reused by the NDV and skew reservation passes.
// Reusing it must be observationally equivalent to a fresh workspace for each
// pass; in particular, source-index entries from an earlier pass must never
// leak into a later candidate set.
func TestJoinOrderFrontierSignatureWorkspaceReuseAcrossReservationPhases(t *testing.T) {
	makeCandidates := func(seed int, count int) []joinOrderDPState {
		candidates := make([]joinOrderDPState, count)
		for i := range candidates {
			state := joinOrderDPState{
				work: uint64(seed*1000 + i*7 + 1),
				rows: uint64(500 + seed*31 + i*13),
				order: []int{i % 11, (i*3 + seed) % 11},
			}
			// Deliberately mix absent statistics, overlapping keys, and
			// candidate-specific keys so the workspace sees changing shapes.
			if i%5 != 0 {
				state.distinct = map[string]uint64{
					"customer": uint64(1 + (i*17+seed*3)%97),
				}
				state.maxFrequency = map[string]uint64{
					"customer": uint64(1 + (i*7+seed)%int(state.rows)),
				}
			}
			if i%7 == 0 {
				if state.distinct == nil {
					state.distinct = make(map[string]uint64)
					state.maxFrequency = make(map[string]uint64)
				}
				key := "region-" + string(rune('a'+i%4))
				state.distinct[key] = uint64(1 + (i*11+seed)%53)
				state.maxFrequency[key] = uint64(1 + (i*5+seed)%int(state.rows))
			}
			candidates[i] = state
		}
		// Include an exact duplicate state to exercise signature deduplication.
		if count > 3 {
			candidates[count-1] = candidates[2]
		}
		return candidates
	}

	workspace := new(joinOrderSignatureWorkspace)
	for phase, seed := range []int{1, 9, 3, 17} {
		candidates := makeCandidates(seed, 48)
		limit := 8 + phase*3
		reused := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: candidates, workspace: workspace},
			limit, phase%2 == 0, nil,
		)
		fresh := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: candidates, workspace: new(joinOrderSignatureWorkspace)},
			limit, phase%2 == 0, nil,
		)
		withoutWorkspace := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: candidates},
			limit, phase%2 == 0, nil,
		)
		if !reflect.DeepEqual(reused, fresh) {
			t.Fatalf("phase %d reused workspace differs from fresh workspace", phase)
		}
		if !reflect.DeepEqual(reused, withoutWorkspace) {
			t.Fatalf("phase %d workspace changes reservation result", phase)
		}
	}
}

// Mutating a source candidate between calls must not leave its previous
// signature associated with the same source index in a reused workspace.
func TestJoinOrderFrontierSignatureWorkspaceInvalidatesChangedSourceState(t *testing.T) {
	candidates := []joinOrderDPState{
		{work: 1, rows: 10, order: []int{0}},
		{work: 4, rows: 100, order: []int{1}, distinct: map[string]uint64{"key": 20}},
		{work: 8, rows: 200, order: []int{2}, maxFrequency: map[string]uint64{"key": 3}},
		{work: 12, rows: 300, order: []int{3}, distinct: map[string]uint64{"key": 80}, maxFrequency: map[string]uint64{"key": 2}},
	}
	workspace := new(joinOrderSignatureWorkspace)
	run := func() map[string]joinOrderDPState {
		return retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
			joinOrderFrontierCandidateSource{states: candidates, workspace: workspace}, 3, false, nil,
		)
	}
	_ = run()
	candidates[1].rows = 7
	candidates[1].work = 99
	candidates[1].order = []int{3, 1}
	candidates[1].distinct["key"] = 2
	got := run()
	want := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: candidates, workspace: new(joinOrderSignatureWorkspace)}, 3, false, nil,
	)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reused workspace retained stale source-index signature\ngot=%v\nwant=%v", got, want)
	}
}


// A pathological statistics shape must not leave oversized scratch buffers
// attached to a workspace that will be reused by later DP states.
func TestJoinOrderSignatureWorkspaceReleasesOversizedScratchBuffers(t *testing.T) {
	const count = joinOrderSignatureWorkspaceMaxRetainedEntries + 64
	workspace := new(joinOrderSignatureWorkspace)

	wideKeys := make(map[string]uint64, count)
	wideFrequencies := make(map[string]map[string]uint64, count)
	for i := 0; i < count; i++ {
		key := fmt.Sprintf("key-%05d", i)
		wideKeys[key] = uint64(i + 1)
		wideFrequencies[key] = map[string]uint64{"value": uint64(i + 1)}
	}
	state := joinOrderDPState{rows: uint64(count * 2), distinct: wideKeys, valueFrequency: wideFrequencies}
	got := workspace.signature(state)
	want := joinOrderStateSignature(state)
	if got != want {
		t.Fatal("bounded workspace changed the signature for a wide key domain")
	}
	if cap(workspace.keys) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		t.Fatalf("retained key scratch capacity = %d, want at most %d", cap(workspace.keys), joinOrderSignatureWorkspaceMaxRetainedEntries)
	}

	wideValues := make(map[string]uint64, count)
	for i := 0; i < count; i++ {
		wideValues[fmt.Sprintf("value-%05d", i)] = uint64(i + 1)
	}
	state = joinOrderDPState{
		rows: uint64(count * 2),
		valueFrequency: map[string]map[string]uint64{"customer": wideValues},
	}
	got = workspace.signature(state)
	want = joinOrderStateSignature(state)
	if got != want {
		t.Fatal("bounded workspace changed the signature for a wide value domain")
	}
	if cap(workspace.values) > joinOrderSignatureWorkspaceMaxRetainedEntries {
		t.Fatalf("retained value scratch capacity = %d, want at most %d", cap(workspace.values), joinOrderSignatureWorkspaceMaxRetainedEntries)
	}
}


// Ordinary workloads should still reuse the backing arrays. The retention
// limit is a safety valve for unusually wide states, not a disable switch.
func TestJoinOrderSignatureWorkspaceRetainsOrdinaryScratchBuffers(t *testing.T) {
	const count = 128
	workspace := new(joinOrderSignatureWorkspace)
	state := joinOrderDPState{
		rows: 10000,
		distinct: make(map[string]uint64, count),
		valueFrequency: make(map[string]map[string]uint64, count),
	}
	for i := 0; i < count; i++ {
		key := fmt.Sprintf("key-%03d", i)
		state.distinct[key] = uint64(i + 1)
		state.valueFrequency[key] = map[string]uint64{
			"north": uint64(i + 1),
			"south": uint64(i + 2),
		}
	}

	first := workspace.signature(state)
	keyCapacity := cap(workspace.keys)
	valueCapacity := cap(workspace.values)
	if keyCapacity == 0 || valueCapacity == 0 {
		t.Fatalf("ordinary signature did not retain scratch buffers: keys=%d values=%d", keyCapacity, valueCapacity)
	}
	second := workspace.signature(state)
	if first != second {
		t.Fatal("reusing ordinary scratch buffers changed the signature")
	}
	if cap(workspace.keys) != keyCapacity || cap(workspace.values) != valueCapacity {
		t.Fatalf("ordinary scratch capacities changed: keys=%d/%d values=%d/%d",
			cap(workspace.keys), keyCapacity, cap(workspace.values), valueCapacity)
	}
}


// Large sources deliberately avoid the O(N) signature cache. Reservation
// winners can nevertheless recur across several keys and across the NDV and
// skew passes. Workspace-backed and uncached paths must retain identical
// representatives while the sparse winner-signature memo is in use.
func TestJoinOrderFrontierSelectedWinnerSignatureReuseAcrossReservationDimensions(t *testing.T) {
	const candidateCount = 96
	const keyCount = 8
	states := make([]joinOrderDPState, candidateCount)
	for index := range states {
		state := joinOrderDPState{
			rows: uint64(1000 + index*37),
			work: uint64((index*7919)%100003 + 1),
			order: []int{index % 13, (index * 5) % 13, (index * 7) % 13},
			distinct: make(map[string]uint64, keyCount),
			maxFrequency: make(map[string]uint64, keyCount),
		}
		for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
			key := fmt.Sprintf("key-%02d", keyIndex)
			state.distinct[key] = uint64(1 + (index*(keyIndex+3)+keyIndex*11)%997)
			state.maxFrequency[key] = uint64(1 + (index*(keyIndex+5)+keyIndex*7)%int(state.rows))
		}
		states[index] = state
	}

	reusedWorkspace := new(joinOrderSignatureWorkspace)
	reused := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: reusedWorkspace},
		8, true, nil,
	)
	freshWorkspace := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)},
		8, true, nil,
	)
	withoutWorkspace := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states},
		8, true, nil,
	)
	if !reflect.DeepEqual(reused, freshWorkspace) {
		t.Fatal("selected-winner signature reuse changed the fresh-workspace frontier")
	}
	if !reflect.DeepEqual(reused, withoutWorkspace) {
		t.Fatal("selected-winner signature reuse changed the workspace-free frontier")
	}
}


// The source-index signature cache uses an empty string as its uncomputed
// sentinel. Even the zero-value DP state must therefore have a non-empty
// canonical signature, and repeated reads must return the same cached value.
func TestJoinOrderFrontierSignatureCacheZeroValueSentinel(t *testing.T) {
	source := joinOrderFrontierCandidateSource{
		states: []joinOrderDPState{{}, {rows: 1}},
		workspace: new(joinOrderSignatureWorkspace),
	}
	source.prepareSignatureCache()
	first := source.at(0)
	if first.signature == "" {
		t.Fatal("zero-value DP state produced an empty signature")
	}
	if source.signatureCache[0] != first.signature {
		t.Fatal("first access did not populate the source-index cache")
	}
	second := source.at(0)
	if second.signature != first.signature {
		t.Fatalf("cached signature changed: first=%q second=%q", first.signature, second.signature)
	}
	if got := source.at(1).signature; got == "" {
		t.Fatal("non-zero DP state produced an empty signature")
	}
}

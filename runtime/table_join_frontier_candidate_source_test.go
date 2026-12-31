package runtime

import (
	"reflect"
	"testing"
)

func TestJoinOrderFrontierCandidateSourceValueCopySharesBackingData(t *testing.T) {
	states := []joinOrderDPState{{rows: 1, work: 10, order: []int{0, 1}}}
	workspace := new(joinOrderSignatureWorkspace)
	source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
	copied := source

	if copied.len() != 1 {
		t.Fatalf("copied source length = %d, want 1", copied.len())
	}
	states[0].work = 7
	got := copied.at(0)
	if got.state.work != 7 {
		t.Fatalf("value-copied source lost shared slice backing data: work = %d, want 7", got.state.work)
	}
	if got.signature == "" {
		t.Fatal("generated candidate source returned an empty signature")
	}
	if copied.workspace != source.workspace {
		t.Fatal("value copy must retain the shared signature workspace")
	}
}

func TestJoinOrderFrontierCandidateSourceWithoutWorkspace(t *testing.T) {
	state := joinOrderDPState{
		rows: 17,
		work: 23,
		order: []int{2, 1},
		distinct: map[string]uint64{"customer": 7},
		maxFrequency: map[string]uint64{"customer": 3},
	}
	source := joinOrderFrontierCandidateSource{states: []joinOrderDPState{state}}
	got := source.at(0).signature
	if want := joinOrderStateSignature(state); got != want {
		t.Fatalf("source without workspace signature = %q, want %q", got, want)
	}

	// Exercise the adaptive bounded-cache branch without a workspace. It must
	// remain equivalent to the direct path and must not require a scratch object.
	states := make([]joinOrderDPState, 6)
	for index := range states {
		states[index] = state
		states[index].rows += uint64(index)
		states[index].work += uint64(index)
		states[index].order = []int{index}
	}
	cached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states}, 4, false, nil,
	)
	uncached := retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
		joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}, 4, false, nil,
	)
	if !reflect.DeepEqual(cached, uncached) {
		t.Fatalf("bounded signature cache changed retention result: cached=%v uncached=%v", cached, uncached)
	}
}

func TestJoinOrderFrontierCandidateSourceRankedValueCopy(t *testing.T) {
	ranked := []joinOrderDPRankedState{{
		state: joinOrderDPState{rows: 3, work: 5, order: []int{2, 0}},
		signature: "stable-signature",
	}}
	source := joinOrderFrontierCandidateSource{ranked: ranked}
	copied := source

	if copied.len() != 1 {
		t.Fatalf("copied ranked source length = %d, want 1", copied.len())
	}
	ranked[0].state.work = 4
	got := copied.at(0)
	if got.state.work != 4 || got.signature != "stable-signature" {
		t.Fatalf("ranked source copy did not preserve shared candidate data: %+v", got)
	}
}

func BenchmarkJoinOrderFrontierCandidateSourceValueAccess(b *testing.B) {
	states := make([]joinOrderDPState, 128)
	workspace := new(joinOrderSignatureWorkspace)
	for i := range states {
		states[i] = joinOrderDPState{rows: uint64(i + 1), work: uint64(i + 10), order: []int{i % 12, (i + 3) % 12}}
	}
	source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		candidate := source.at(i % len(states))
		if candidate.signature == "" {
			b.Fatal("empty generated signature")
		}
	}
}

func BenchmarkJoinOrderFrontierRankedSourceValueAccess(b *testing.B) {
	ranked := make([]joinOrderDPRankedState, 128)
	for i := range ranked {
		ranked[i] = joinOrderDPRankedState{
			state: joinOrderDPState{rows: uint64(i + 1), work: uint64(i + 10), order: []int{i % 12, (i + 3) % 12}},
			signature: "precomputed-signature",
		}
	}
	source := joinOrderFrontierCandidateSource{ranked: ranked}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		candidate := source.at(i % len(ranked))
		if candidate.signature == "" {
			b.Fatal("empty ranked signature")
		}
	}
}


func TestJoinOrderFrontierCandidateSourceSignatureCacheSurvivesWorkspaceReuse(t *testing.T) {
	states := []joinOrderDPState{
		{
			rows: 10,
			work: 20,
			distinct: map[string]uint64{"customer|id": 7},
			maxFrequency: map[string]uint64{"customer|id": 3},
			valueFrequency: map[string]map[string]uint64{
				"customer|id": {"north": 4, "south": 6},
			},
		},
		{
			rows: 99,
			work: 1,
			distinct: map[string]uint64{"order:id": 11, "region": 5},
			maxFrequency: map[string]uint64{"order:id": 17, "orphan": 2},
		},
	}
	workspace := new(joinOrderSignatureWorkspace)
	source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
	source.prepareSignatureCache()

	first := source.at(0)
	if first.signature == "" {
		t.Fatal("first candidate signature is empty")
	}
	// Force the shared scratch workspace through a different, larger shape.
	workspace.signature(states[1])
	repeated := source.at(0)
	if repeated.signature != first.signature {
		t.Fatalf("cached signature changed after workspace reuse: got %q want %q", repeated.signature, first.signature)
	}
	second := source.at(1)
	if second.signature == "" || second.signature == first.signature {
		t.Fatalf("second candidate signature is empty or unexpectedly identical: first=%q second=%q", first.signature, second.signature)
	}
	if got := source.at(1).signature; got != second.signature {
		t.Fatalf("second cached signature changed: got %q want %q", got, second.signature)
	}
}

func BenchmarkJoinOrderFrontierCandidateSourceRepeatedAccess(b *testing.B) {
	states := make([]joinOrderDPState, 64)
	for i := range states {
		states[i] = joinOrderDPState{
			rows: uint64(i + 10),
			work: uint64(i + 100),
			distinct: map[string]uint64{
				"customer_id": uint64(i + 1),
				"region_id": uint64(i + 2),
			},
			maxFrequency: map[string]uint64{
				"customer_id": uint64(i + 3),
				"region_id": uint64(i + 4),
			},
		}
	}
	b.Run("recompute_signature_each_pass", func(b *testing.B) {
		source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for pass := 0; pass < 3; pass++ {
				for index := range states {
					joinOrderSignatureBenchmarkSink = source.at(index).signature
				}
			}
		}
	})
	b.Run("cache_signature_across_passes", func(b *testing.B) {
		source := joinOrderFrontierCandidateSource{states: states, workspace: new(joinOrderSignatureWorkspace)}
		source.prepareSignatureCache()
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			for pass := 0; pass < 3; pass++ {
				for index := range states {
					joinOrderSignatureBenchmarkSink = source.at(index).signature
				}
			}
		}
	})
}

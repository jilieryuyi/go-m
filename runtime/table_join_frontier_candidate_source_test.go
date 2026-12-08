package runtime

import "testing"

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

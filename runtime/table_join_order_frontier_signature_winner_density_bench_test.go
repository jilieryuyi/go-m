package runtime

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var joinOrderReservationWinnerDensitySink map[string]joinOrderDPState
var joinOrderContinuationRankedSink []joinOrderDPRankedState
var joinOrderContinuationIndexesSink []int

// BenchmarkJoinOrderFrontierReservationSignatureWinnerDensity isolates the
// second-pass signature work at two ends of the winner-density spectrum.
// Sparse workloads make one candidate win every future key; dense workloads
// distribute key winners across candidates. Candidate construction is outside
// the timed region, while signature generation and frontier reservation are
// included.
func BenchmarkJoinOrderFrontierReservationSignatureWinnerDensity(b *testing.B) {
	const candidateCount = 128
	const frontierLimit = 32
	for _, keyCount := range []int{4, 16, 64, 256} {
		for _, density := range []string{"sparse_winner", "many_winners"} {
			for _, workspaceMode := range []string{"reused_workspace", "no_workspace"} {
				b.Run(fmt.Sprintf("keys_%03d/%s/%s", keyCount, density, workspaceMode), func(b *testing.B) {
				states := make([]joinOrderDPState, candidateCount)
				for candidateIndex := range states {
					rows := uint64(10000 + candidateIndex)
					state := joinOrderDPState{
						work: uint64(candidateIndex + 1),
						rows: rows,
						order: []int{candidateIndex},
						distinct: make(map[string]uint64, keyCount),
						maxFrequency: make(map[string]uint64, keyCount),
					}
					for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
						winner := candidateCount - 1
						if density == "many_winners" {
							winner = keyIndex % candidateCount
						}
						key := fmt.Sprintf("future-key-%03d", keyIndex)
						ndv := uint64(100 + candidateIndex)
						maxFrequency := uint64(100 + candidateIndex)
						if candidateIndex == winner {
							ndv = rows
							maxFrequency = 1
						}
						state.distinct[key] = ndv
						state.maxFrequency[key] = maxFrequency
					}
					states[candidateIndex] = state
				}
				var workspace *joinOrderSignatureWorkspace
				if workspaceMode == "reused_workspace" {
					workspace = new(joinOrderSignatureWorkspace)
				}
				source := joinOrderFrontierCandidateSource{
					states: states,
					workspace: workspace,
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					joinOrderReservationWinnerDensitySink =
						retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, frontierLimit, false, nil,
						)
				}
				})
			}
		}
	}
}

// BenchmarkJoinOrderFrontierReservationBoundedSignatureCache measures the
// adaptive cache boundary around a fixed frontier limit. Candidate sets up to
// twice the limit can reuse signatures from the first pass; larger sets keep
// the sparse-winner second-pass strategy.
func BenchmarkJoinOrderFrontierReservationBoundedSignatureCache(b *testing.B) {
	const frontierLimit = 32
	for _, candidateCount := range []int{33, 48, 64, 65, 96, 128} {
		for _, workspaceMode := range []string{"reused_workspace", "no_workspace"} {
			b.Run(fmt.Sprintf("candidates_%03d/%s", candidateCount, workspaceMode), func(b *testing.B) {
				states := make([]joinOrderDPState, candidateCount)
				for candidateIndex := range states {
					rows := uint64(10000 + candidateIndex)
					states[candidateIndex] = joinOrderDPState{
						rows: rows,
						work: uint64(candidateIndex + 1),
						order: []int{candidateIndex},
						distinct: map[string]uint64{
							"customer": uint64(100 + candidateIndex),
							"region": uint64(50 + candidateIndex),
						},
						maxFrequency: map[string]uint64{
							"customer": uint64(10 + candidateIndex),
							"region": uint64(5 + candidateIndex),
						},
					}
				}
				var workspace *joinOrderSignatureWorkspace
				if workspaceMode == "reused_workspace" {
					workspace = new(joinOrderSignatureWorkspace)
				}
				source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					joinOrderReservationWinnerDensitySink =
						retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
							source, frontierLimit, false, nil,
						)
				}
			})
		}
	}
}



// BenchmarkJoinOrderFrontierReservationTieHeavy measures reservation scans
// where work and relation order tie frequently, forcing the stable signature
// tie-breaker to participate in per-key winner selection.
func BenchmarkJoinOrderFrontierReservationTieHeavy(b *testing.B) {
	const candidateCount = 128
	const frontierLimit = 32
	for _, keyCount := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("keys_%03d", keyCount), func(b *testing.B) {
			states := make([]joinOrderDPState, candidateCount)
			for candidateIndex := range states {
				state := joinOrderDPState{
					work: 1,
					rows: uint64(10000 + candidateIndex),
					order: []int{0, 1},
					distinct: make(map[string]uint64, keyCount),
					maxFrequency: make(map[string]uint64, keyCount),
				}
				for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
					key := fmt.Sprintf("tie-key-%03d", keyIndex)
					state.distinct[key] = uint64(100 + candidateIndex + keyIndex)
					state.maxFrequency[key] = uint64(1 + (candidateIndex+keyIndex)%17)
				}
				states[candidateIndex] = state
			}
			source := joinOrderFrontierCandidateSource{states: states}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				joinOrderReservationWinnerDensitySink =
					retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
						source, frontierLimit, false, nil,
					)
			}
		})
	}
}


// BenchmarkJoinOrderFrontierReservationFrequencyOnlyKeys measures map sizing
// when maxFrequency contains many entries that are not joinable distinct keys.
// Those entries are probed only for distinct keys and must not size byKey.
func BenchmarkJoinOrderFrontierReservationFrequencyOnlyKeys(b *testing.B) {
	const candidateCount = 128
	const frontierLimit = 32
	states := make([]joinOrderDPState, candidateCount)
	for candidateIndex := range states {
		state := joinOrderDPState{
			work: uint64(candidateIndex + 1),
			rows: uint64(10000 + candidateIndex*17),
			order: []int{candidateIndex % 13, (candidateIndex*5 + 3) % 13},
			distinct: make(map[string]uint64, 4),
			maxFrequency: make(map[string]uint64, 260),
			confidenceLineage: uint16(candidateIndex % 8),
			feedbackApplied: candidateIndex%4 != 0,
		}
		for keyIndex := 0; keyIndex < 4; keyIndex++ {
			key := fmt.Sprintf("join-key-%02d", keyIndex)
			state.distinct[key] = uint64(100 + candidateIndex + keyIndex)
			state.maxFrequency[key] = uint64(2 + (candidateIndex+keyIndex)%17)
		}
		for keyIndex := 0; keyIndex < 256; keyIndex++ {
			state.maxFrequency[fmt.Sprintf("frequency-only-%03d", keyIndex)] = uint64(1 + keyIndex%11)
		}
		states[candidateIndex] = state
	}
	source := joinOrderFrontierCandidateSource{states: states}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		joinOrderReservationWinnerDensitySink =
			retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
				source, frontierLimit, false, nil,
			)
	}
}

// BenchmarkJoinOrderFrontierReservationCandidateScale measures how reservation
// cost scales beyond the frontier budget. It keeps construction outside the
// timed region and compares Workspace memoization with the sparse no-Workspace
// signature path across candidate and key cardinalities.
func BenchmarkJoinOrderFrontierReservationCandidateScale(b *testing.B) {
	const frontierLimit = 32
	for _, candidateCount := range []int{128, 256, 512, 1024} {
		for _, keyCount := range []int{4, 32, 128, 256} {
			for _, density := range []string{"sparse_winner", "many_winners"} {
				for _, workspaceMode := range []string{"reused_workspace", "no_workspace"} {
					name := fmt.Sprintf("candidates_%04d/keys_%02d/%s/%s", candidateCount, keyCount, density, workspaceMode)
					b.Run(name, func(b *testing.B) {
						states := make([]joinOrderDPState, candidateCount)
						for candidateIndex := range states {
							rows := uint64(10000 + candidateIndex*13)
							state := joinOrderDPState{
								work: uint64(1 + (candidateIndex*37)%candidateCount),
								rows: rows,
								order: []int{candidateIndex % 16, (candidateIndex*7 + 3) % 16},
								distinct: make(map[string]uint64, keyCount),
								maxFrequency: make(map[string]uint64, keyCount),
							}
							for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
								winner := candidateCount - 1
								if density == "many_winners" {
									winner = keyIndex
								}
								key := fmt.Sprintf("scale-key-%02d", keyIndex)
								ndv := uint64(10 + (candidateIndex*19+keyIndex*23)%candidateCount)
								frequency := uint64(2 + (candidateIndex*11+keyIndex*5)%97)
								if candidateIndex == winner {
									ndv = rows
									frequency = 1
								}
								state.distinct[key] = ndv
								state.maxFrequency[key] = frequency
							}
							states[candidateIndex] = state
						}
						var workspace *joinOrderSignatureWorkspace
						if workspaceMode == "reused_workspace" {
							workspace = new(joinOrderSignatureWorkspace)
						}
					source := joinOrderFrontierCandidateSource{states: states, workspace: workspace}
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							joinOrderReservationWinnerDensitySink =
								retainJoinOrderDPFrontierGeneratedWithStableRankAndCardinalityReserve(
									source, frontierLimit, false, nil,
								)
						}
					})
				}
			}
		}
	}
}

// BenchmarkJoinOrderContinuationRepresentation compares sorting the current
// ranked-state continuation slice with sorting compact source indexes. The
// ranked records and signatures are prepared before timing; both variants
// perform the same stable candidate comparison and produce the same order.
// This isolates representation cost without changing production behavior.
func BenchmarkJoinOrderContinuationRepresentation(b *testing.B) {
	for _, candidateCount := range []int{128, 512, 1024, 2048, 4096, 8192} {
		ranked := make([]joinOrderDPRankedState, candidateCount)
		for i := range ranked {
			state := joinOrderDPState{
				work: uint64(1 + (i*37)%candidateCount),
				rows: uint64(10000 + i*13),
				order: []int{i % 16, (i*7 + 3) % 16},
				distinct: map[string]uint64{"key": uint64(i + 1)},
			}
			ranked[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
		}
		compare := func(left, right joinOrderDPRankedState) int {
			return compareJoinOrderDPRankedState(left, right, nil)
		}
		b.Run(fmt.Sprintf("candidates_%04d/full_ranked_state", candidateCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				items := append([]joinOrderDPRankedState(nil), ranked...)
				slices.SortFunc(items, compare)
				joinOrderContinuationRankedSink = items
			}
		})
		b.Run(fmt.Sprintf("candidates_%04d/compact_indexes", candidateCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				indexes := make([]int, candidateCount)
				for j := range indexes {
					indexes[j] = j
				}
				slices.SortFunc(indexes, func(left, right int) int {
					return compare(ranked[left], ranked[right])
				})
				joinOrderContinuationIndexesSink = indexes
			}
		})
		source := joinOrderFrontierCandidateSource{ranked: ranked}
		b.Run(fmt.Sprintf("candidates_%04d/compact_indexes_source_lookup", candidateCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				indexes := make([]int, candidateCount)
				for j := range indexes {
					indexes[j] = j
				}
				slices.SortFunc(indexes, func(left, right int) int {
					return compare(source.stateAt(left), source.stateAt(right))
				})
				joinOrderContinuationIndexesSink = indexes
			}
		})
	}
}

func TestJoinOrderStatsOverlayProbePreservesParentAndZeroValuePresence(t *testing.T) {
	parent := map[string]uint64{"unchanged": 7, "overridden": 11, "present-zero": 0}
	delta := map[string]uint64{"overridden": 13, "new-zero": 0}
	overlay := joinOrderStatsOverlayProbe{parent: parent, delta: delta}
	cases := []struct {
		key string
		want uint64
		present bool
	}{
		{"unchanged", 7, true},
		{"overridden", 13, true},
		{"present-zero", 0, true},
		{"new-zero", 0, true},
		{"missing", 0, false},
	}
	for _, tc := range cases {
		if got := overlay.value(tc.key); got != tc.want {
			t.Errorf("value(%q) = %d, want %d", tc.key, got, tc.want)
		}
		if got := overlay.has(tc.key); got != tc.present {
			t.Errorf("has(%q) = %v, want %v", tc.key, got, tc.present)
		}
	}
	materialized := overlay.materialize()
	if !reflect.DeepEqual(materialized, map[string]uint64{
		"unchanged": 7, "overridden": 13, "present-zero": 0, "new-zero": 0,
	}) {
		t.Fatalf("materialized overlay = %v", materialized)
	}
	if !reflect.DeepEqual(parent, map[string]uint64{"unchanged": 7, "overridden": 11, "present-zero": 0}) {
		t.Fatalf("overlay mutated parent map: %v", parent)
	}
}

func TestJoinOrderDiagnosticCompactRankHelperPreservesFirstDuplicateRank(t *testing.T) {
	ranked := make([]joinOrderDPRankedState, 0, 8)
	appendState := func(work uint64, order []int, distinct uint64) {
		state := joinOrderDPState{
			work: work,
			rows: 1000 + work,
			order: append([]int(nil), order...),
			distinct: map[string]uint64{"shared-key": distinct},
		}
		ranked = append(ranked, joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)})
	}
	appendState(4, []int{0, 1}, 10)
	appendState(2, []int{2, 1}, 20)
	appendState(2, []int{1, 2}, 30)
	appendState(3, []int{0, 2}, 40)
	appendState(2, []int{2, 1}, 20) // duplicate of candidate 1
	appendState(1, []int{1, 0}, 50)
	appendState(3, []int{2, 0}, 60)
	appendState(4, []int{0, 1}, 10) // duplicate of candidate 0

	stableRank := []int{3, 0, 2}
	indexes, rankBySignature := rankJoinOrderFrontierCandidateIndexes(ranked, stableRank)
	if len(indexes) != len(ranked) {
		t.Fatalf("ranked index count = %d, want %d", len(indexes), len(ranked))
	}
	seen := make([]bool, len(ranked))
	for position, index := range indexes {
		if index < 0 || index >= len(ranked) || seen[index] {
			t.Fatalf("invalid or duplicate source index %d at position %d", index, position)
		}
		seen[index] = true
		if position > 0 && compareJoinOrderDPRankedState(ranked[indexes[position-1]], ranked[index], stableRank) > 0 {
			t.Fatalf("indexes are not ordered at position %d", position)
		}
	}
	for index, ok := range seen {
		if !ok { t.Fatalf("source index %d was omitted", index) }
	}
	firstRank := make(map[string]int)
	for rank, index := range indexes {
		signature := ranked[index].signature
		if _, exists := firstRank[signature]; !exists { firstRank[signature] = rank + 1 }
	}
	if len(rankBySignature) != len(firstRank) {
		t.Fatalf("rank signature count = %d, want %d", len(rankBySignature), len(firstRank))
	}
	for signature, want := range firstRank {
		if got := rankBySignature[signature]; got != want {
			t.Fatalf("signature %q first rank = %d, want %d", signature, got, want)
		}
	}
}

func TestJoinOrderContinuationIndexSortMatchesRankedSort(t *testing.T) {
	for _, candidateCount := range []int{1, 2, 128, 512, 1024} {
		ranked := make([]joinOrderDPRankedState, candidateCount)
		for i := range ranked {
			state := joinOrderDPState{
				work: uint64(1 + (i*37)%candidateCount),
				rows: uint64(10000 + i*13),
				order: []int{i % 16, (i*7 + 3) % 16},
				distinct: map[string]uint64{"key": uint64(i + 1)},
			}
			ranked[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
		}
		compare := func(left, right joinOrderDPRankedState) int {
			if left.state.work < right.state.work {
				return -1
			}
			if left.state.work > right.state.work {
				return 1
			}
			if order := compareJoinOrderRelationOrder(left.state.order, right.state.order); order != 0 {
				return order
			}
			return strings.Compare(left.signature, right.signature)
		}
		expected := append([]joinOrderDPRankedState(nil), ranked...)
		slices.SortFunc(expected, compare)
		indexes := make([]int, candidateCount)
		for i := range indexes {
			indexes[i] = i
		}
		slices.SortFunc(indexes, func(left, right int) int {
			return compare(ranked[left], ranked[right])
		})
		for position, index := range indexes {
			if got, want := ranked[index].signature, expected[position].signature; got != want {
				t.Fatalf("candidate count %d position %d: index sort signature %q, ranked sort signature %q", candidateCount, position, got, want)
			}
		}
	}
}

func TestJoinOrderContinuationIndexSortStableRankAndDuplicateSignatures(t *testing.T) {
	ranked := make([]joinOrderDPRankedState, 0, 8)
	appendState := func(work uint64, order []int, distinct uint64) {
		state := joinOrderDPState{
			work: work,
			rows: 1000 + work,
			order: append([]int(nil), order...),
			distinct: map[string]uint64{"shared-key": distinct},
		}
		ranked = append(ranked, joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		})
	}
	appendState(4, []int{0, 1}, 10)
	appendState(2, []int{2, 1}, 20)
	appendState(2, []int{1, 2}, 30)
	appendState(3, []int{0, 2}, 40)
	appendState(2, []int{2, 1}, 20) // duplicate signature
	appendState(1, []int{1, 0}, 50)
	appendState(3, []int{2, 0}, 60)
	appendState(4, []int{0, 1}, 10) // second duplicate signature

	// Stable relation identity intentionally differs from the numeric order
	// of relation indexes. The production comparator uses this mapping before
	// falling back to the state signature.
	stableRank := []int{3, 0, 2}
	compare := func(left, right joinOrderDPRankedState) int {
		return compareJoinOrderDPRankedState(left, right, stableRank)
	}

	expected := append([]joinOrderDPRankedState(nil), ranked...)
	slices.SortFunc(expected, compare)
	indexes := make([]int, len(ranked))
	for i := range indexes {
		indexes[i] = i
	}
	slices.SortFunc(indexes, func(left, right int) int {
		return compare(ranked[left], ranked[right])
	})

	duplicateCounts := make(map[string]int)
	for _, item := range ranked {
		duplicateCounts[item.signature]++
	}
	gotCounts := make(map[string]int)
	for position, index := range indexes {
		got := ranked[index]
		want := expected[position]
		if got.signature != want.signature {
			t.Fatalf("position %d: index sort signature %q, ranked sort signature %q", position, got.signature, want.signature)
		}
		gotCounts[got.signature]++
		if position > 0 && compare(ranked[indexes[position-1]], got) > 0 {
			t.Fatalf("index sort is not ordered at position %d", position)
		}
	}
	if len(gotCounts) != len(duplicateCounts) {
		t.Fatalf("signature cardinality changed: got %d, want %d", len(gotCounts), len(duplicateCounts))
	}
	for signature, want := range duplicateCounts {
		if got := gotCounts[signature]; got != want {
			t.Fatalf("signature %q count = %d, want %d", signature, got, want)
		}
	}
}


func TestJoinOrderContinuationSourceLookupMatchesRankedSort(t *testing.T) {
	for _, candidateCount := range []int{0, 1, 2, 17, 64} {
		ranked := make([]joinOrderDPRankedState, candidateCount)
		states := make([]joinOrderDPState, candidateCount)
		for i := range states {
			state := joinOrderDPState{
				work: uint64((i * 11) % 7),
				rows: uint64(1000 + i*19),
				order: []int{i % 9, (i*5 + 2) % 9},
				distinct: map[string]uint64{
					"customer": uint64(1 + (i*13)%23),
					"region": uint64(1 + (i*7)%11),
				},
				maxFrequency: map[string]uint64{
					"customer": uint64(1 + (i*3)%17),
				},
			}
			states[i] = state
			ranked[i] = joinOrderDPRankedState{
				state: state,
				signature: joinOrderStateSignature(state),
			}
		}

		stableRank := []int{4, 1, 7, 0, 8, 2, 6, 3, 5}
		compare := func(left, right joinOrderDPRankedState) int {
			if left.state.work < right.state.work {
				return -1
			}
			if left.state.work > right.state.work {
				return 1
			}
			if order := compareJoinOrderByStableRank(left.state.order, right.state.order, stableRank); order != 0 {
				return order
			}
			return strings.Compare(left.signature, right.signature)
		}

		expected := append([]joinOrderDPRankedState(nil), ranked...)
		slices.SortFunc(expected, compare)

		source := joinOrderFrontierCandidateSource{states: states}
		indexes := make([]int, candidateCount)
		for i := range indexes {
			indexes[i] = i
		}
		slices.SortFunc(indexes, func(left, right int) int {
			return compare(source.stateAt(left), source.stateAt(right))
		})

		seen := make([]bool, candidateCount)
		for position, index := range indexes {
			if index < 0 || index >= candidateCount {
				t.Fatalf("candidate count %d: index %d out of range", candidateCount, index)
			}
			if seen[index] {
				t.Fatalf("candidate count %d: source index %d appears more than once", candidateCount, index)
			}
			seen[index] = true
			got := source.stateAt(index)
			want := expected[position]
			if got.signature != want.signature {
				t.Fatalf("candidate count %d position %d: source lookup signature %q, ranked signature %q", candidateCount, position, got.signature, want.signature)
			}
			if position > 0 && compare(source.stateAt(indexes[position-1]), got) > 0 {
				t.Fatalf("candidate count %d: source-index sort is not ordered at position %d", candidateCount, position)
			}
		}
		for index, present := range seen {
			if !present {
				t.Fatalf("candidate count %d: source index %d was lost", candidateCount, index)
			}
		}
	}
}


func TestJoinOrderContinuationComparatorLawsAcrossGeneratedCandidates(t *testing.T) {
	const candidateCount = 257
	stableRank := make([]int, 19)
	for i := range stableRank {
		stableRank[i] = (i * 7) % len(stableRank)
	}

	states := make([]joinOrderDPState, candidateCount)
	ranked := make([]joinOrderDPRankedState, candidateCount)
	for i := range states {
		order := []int{
			(i*11 + 3) % len(stableRank),
			(i*17 + 5) % len(stableRank),
			(i*23 + 7) % len(stableRank),
		}
		state := joinOrderDPState{
			work: uint64((i * 29) % 31),
			rows: uint64(100 + (i*37)%1009),
			order: order,
			distinct: map[string]uint64{
				"customer": uint64(1 + (i*13)%97),
				"region": uint64(1 + (i*19)%53),
			},
		}
		states[i] = state
		ranked[i] = joinOrderDPRankedState{
			state: state,
			signature: joinOrderStateSignature(state),
		}
	}

	compare := func(left, right joinOrderDPRankedState) int {
		if left.state.work < right.state.work {
			return -1
		}
		if left.state.work > right.state.work {
			return 1
		}
		if order := compareJoinOrderByStableRank(left.state.order, right.state.order, stableRank); order != 0 {
			return order
		}
		return strings.Compare(left.signature, right.signature)
	}

	// Exhaustive pair checks catch asymmetric tie-breaking and accidental
	// dependence on the order in which a comparator receives its operands.
	for i := range ranked {
		if compare(ranked[i], ranked[i]) != 0 {
			t.Fatalf("candidate %d does not compare equal to itself", i)
		}
		for j := range ranked {
			forward := compare(ranked[i], ranked[j])
			reverse := compare(ranked[j], ranked[i])
			if (forward < 0 && reverse <= 0) || (forward > 0 && reverse >= 0) || (forward == 0 && reverse != 0) {
				t.Fatalf("antisymmetry violated for candidates %d and %d: forward=%d reverse=%d", i, j, forward, reverse)
			}
		}
	}

	// Deterministic triples cover transitivity without introducing random
	// seeds or making test failures difficult to reproduce.
	for i := 0; i < len(ranked); i += 3 {
		for j := 1; j < len(ranked); j += 7 {
			for k := 2; k < len(ranked); k += 11 {
				ij := compare(ranked[i], ranked[j])
				jk := compare(ranked[j], ranked[k])
				ik := compare(ranked[i], ranked[k])
				if ij <= 0 && jk <= 0 && ik > 0 {
					t.Fatalf("transitivity violated for candidates %d, %d, %d", i, j, k)
				}
			}
		}
	}

	// The source-backed view must expose the same comparator relation as the
	// pre-ranked view for every pair, not merely produce one matching sort.
	source := joinOrderFrontierCandidateSource{states: states}
	for i := range ranked {
		for j := range ranked {
			got := compare(source.stateAt(i), source.stateAt(j))
			want := compare(ranked[i], ranked[j])
			if got != want {
				t.Fatalf("source comparator differs for candidates %d and %d: got=%d want=%d", i, j, got, want)
			}
		}
	}
}


// BenchmarkJoinOrderDiagnosticRankRepresentation measures the diagnostic-only
// ranking path. Production now sorts indexes to avoid copying ranked DP states.
var joinOrderExactHistogramPlanSink JoinOrderPlan

// BenchmarkJoinOrderExactHistogramInputSharing measures planning with caller-
// owned exact histograms at increasing bucket cardinalities. The input maps
// are built outside the timed loop; planning must treat them as immutable.
// joinOrderStatsOverlayProbe models a persistent parent-plus-delta statistics
// view. It is benchmark-only until end-to-end planner measurements justify
// changing the production DP-state representation.
type joinOrderStatsOverlayProbe struct {
	parent map[string]uint64
	delta map[string]uint64
}

func (overlay joinOrderStatsOverlayProbe) value(key string) uint64 {
	if value, ok := overlay.delta[key]; ok { return value }
	return overlay.parent[key]
}

func (overlay joinOrderStatsOverlayProbe) has(key string) bool {
	if _, ok := overlay.delta[key]; ok { return true }
	_, ok := overlay.parent[key]
	return ok
}

func (overlay joinOrderStatsOverlayProbe) materialize() map[string]uint64 {
	result := cloneJoinDistinctCapacity(overlay.parent, len(overlay.delta))
	for key, value := range overlay.delta { result[key] = value }
	return result
}

var joinOrderStatsOverlayProbeSink map[string]uint64
var joinOrderStatsOverlayValueSink uint64

func BenchmarkJoinOrderStatsCopyOnWriteVersusOverlay(b *testing.B) {
	for _, parentSize := range []int{128, 1024, 8192} {
		for _, updateCount := range []int{4, 16} {
			parent := make(map[string]uint64, parentSize)
			for i := 0; i < parentSize; i++ { parent[fmt.Sprintf("key-%05d", i)] = uint64(i + 1) }
			delta := make(map[string]uint64, updateCount)
			for i := 0; i < updateCount; i++ { delta[fmt.Sprintf("key-%05d", parentSize+i)] = uint64(i + 7) }
			name := fmt.Sprintf("parent_%05d/updates_%02d", parentSize, updateCount)
			b.Run(name+"/copy_on_write", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					copy := cloneJoinDistinctCapacity(parent, updateCount)
					for key, value := range delta { copy[key] = value }
					joinOrderStatsOverlayProbeSink = copy
				}
			})
			b.Run(name+"/overlay_lookup", func(b *testing.B) {
				overlay := joinOrderStatsOverlayProbe{parent: parent, delta: delta}
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					var sum uint64
					for key := range parent { sum += overlay.value(key) }
					for key := range delta { sum += overlay.value(key) }
					joinOrderStatsOverlayValueSink = sum
				}
			})
			b.Run(name+"/overlay_materialize", func(b *testing.B) {
				overlay := joinOrderStatsOverlayProbe{parent: parent, delta: delta}
				b.ReportAllocs()
				for i := 0; i < b.N; i++ { joinOrderStatsOverlayProbeSink = overlay.materialize() }
			})
		}
	}
}

func BenchmarkJoinOrderStatsDenseRowCapCopyOnWriteVersusOverlay(b *testing.B) {
	for _, parentSize := range []int{128, 1024, 8192} {
		parent := make(map[string]uint64, parentSize)
		for i := 0; i < parentSize; i++ {
			parent[fmt.Sprintf("key-%05d", i)] = uint64(parentSize + i + 1)
		}
		name := fmt.Sprintf("parent_%05d", parentSize)
		b.Run(name+"/copy_on_write", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				branch := cloneJoinDistinctCapacity(parent, 0)
				for key, value := range branch {
					if value > uint64(parentSize) { branch[key] = uint64(parentSize) }
				}
				joinOrderStatsOverlayProbeSink = branch
			}
		})
		b.Run(name+"/overlay_build_and_materialize", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				delta := make(map[string]uint64, parentSize)
				for key, value := range parent {
					if value > uint64(parentSize) { delta[key] = uint64(parentSize) }
				}
				overlay := joinOrderStatsOverlayProbe{parent: parent, delta: delta}
				joinOrderStatsOverlayProbeSink = overlay.materialize()
			}
		})
	}
}

var joinOrderSignatureWorkspaceSink string

func BenchmarkJoinOrderStateSignatureWorkspaceReuse(b *testing.B) {
	for _, keyCount := range []int{1, 4, 16, 64} {
		states := make([]joinOrderDPState, 32)
		for stateIndex := range states {
			state := joinOrderDPState{
				rows: uint64(10000 + stateIndex),
				distinct: make(map[string]uint64, keyCount),
				maxFrequency: make(map[string]uint64, keyCount),
				valueFrequency: make(map[string]map[string]uint64, keyCount),
			}
			for keyIndex := 0; keyIndex < keyCount; keyIndex++ {
				key := fmt.Sprintf("key-%03d", keyIndex)
				state.distinct[key] = uint64(keyIndex + 1)
				state.maxFrequency[key] = uint64(keyIndex + 3)
				buckets := make(map[string]uint64, 4)
				for valueIndex := 0; valueIndex < 4; valueIndex++ {
					buckets[fmt.Sprintf("value-%02d", valueIndex)] = uint64(valueIndex + 1)
				}
				state.valueFrequency[key] = buckets
			}
			states[stateIndex] = state
		}
		b.Run(fmt.Sprintf("keys_%02d/reused_workspace", keyCount), func(b *testing.B) {
			workspace := new(joinOrderSignatureWorkspace)
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for _, state := range states {
					joinOrderSignatureWorkspaceSink = workspace.signature(state)
				}
			}
		})
		b.Run(fmt.Sprintf("keys_%02d/fresh_workspace", keyCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				for _, state := range states {
					joinOrderSignatureWorkspaceSink = joinOrderStateSignature(state)
				}
			}
		})
	}
}

func BenchmarkJoinOrderExactHistogramInputSharing(b *testing.B) {
	for _, bucketCount := range []int{64, 1024, 8192} {
		relations := make([]JoinOrderRelation, 2)
		for relationIndex := range relations {
			buckets := make(map[string]uint64, bucketCount)
			for keyIndex := 0; keyIndex < bucketCount; keyIndex++ {
				buckets[fmt.Sprintf("value-%05d", keyIndex)] = 1
			}
			relations[relationIndex] = JoinOrderRelation{
				Name: fmt.Sprintf("relation-%d", relationIndex),
				Rows: uint64(bucketCount),
				DistinctKeys: map[string]uint64{"k": uint64(bucketCount)},
				KeyFrequencyByValue: map[string]map[string]uint64{"k": buckets},
			}
		}
		predicates := []JoinOrderPredicate{{LeftRelation: 0, RightRelation: 1, LeftKey: "k", RightKey: "k"}}
		b.Run(fmt.Sprintf("buckets_%05d", bucketCount), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				plan, err := OptimizeInnerJoinOrder(relations, predicates)
				if err != nil { b.Fatal(err) }
				joinOrderExactHistogramPlanSink = plan
			}
		})
	}
}

func BenchmarkJoinOrderDiagnosticRankRepresentation(b *testing.B) {
	for _, candidateCount := range []int{128, 512, 2048, 8192} {
		ranked := make([]joinOrderDPRankedState, candidateCount)
		for i := range ranked {
			state := joinOrderDPState{
				work: uint64((i * 37) % candidateCount),
				rows: uint64(10000 + i*13),
				order: []int{i % 16, (i*7 + 3) % 16},
				distinct: map[string]uint64{"key": uint64(i + 1)},
			}
			ranked[i] = joinOrderDPRankedState{state: state, signature: joinOrderStateSignature(state)}
		}
		compare := func(left, right joinOrderDPRankedState) int {
			return compareJoinOrderDPRankedState(left, right, nil)
		}
		b.Run(fmt.Sprintf("candidates_%04d/copy_ranked_states", candidateCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				items := append([]joinOrderDPRankedState(nil), ranked...)
				slices.SortFunc(items, compare)
				joinOrderContinuationRankedSink = items
			}
		})
		b.Run(fmt.Sprintf("candidates_%04d/sort_indexes", candidateCount), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				indexes := make([]int, len(ranked))
				for index := range indexes { indexes[index] = index }
				slices.SortFunc(indexes, func(left, right int) int {
					return compare(ranked[left], ranked[right])
				})
				joinOrderContinuationIndexesSink = indexes
			}
		})
	}
}

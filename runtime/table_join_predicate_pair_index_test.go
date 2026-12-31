package runtime

import (
	"fmt"
	"sort"
	"strconv"
	"testing"
)

func TestJoinOrderPredicatePairIndexMatchesAdjacencyScan(t *testing.T) {
	for _, relationCount := range []int{4, 8, 12} {
		for _, dense := range []bool{false, true} {
			relations, predicates := makeJoinOrderCompositeBenchmarkInput(relationCount, dense)
			_ = relations
			byPair := buildJoinOrderPredicatePairIndex(relationCount, predicates)
			adjacent := make([][]int, relationCount)
			for index, predicate := range predicates {
				adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], index)
				adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], index)
			}
			usePairIndex := shouldUseJoinOrderPredicatePairIndex(relationCount, predicates)
			if relationCount == 12 && usePairIndex != dense {
				t.Fatalf("relations=%d dense=%v: pair index selection=%v", relationCount, dense, usePairIndex)
			}
			for candidate := 0; candidate < relationCount; candidate++ {
				prefix := make([]int, 0, relationCount-1)
				for relation := 0; relation < relationCount; relation++ {
					if relation != candidate && (relation*3+candidate)%4 != 0 {
						prefix = append(prefix, relation)
					}
				}
				got := appendJoinOrderConnectingPredicates(nil, candidate, prefix, byPair)
				hybrid := append([]int(nil), got...)
				if !usePairIndex {
					hybrid = appendJoinOrderConnectingPredicatesFromAdjacency(nil, candidate, prefix, adjacent, predicates)
				}
				want := make([]int, 0, len(got))
				inPrefix := make([]bool, relationCount)
				for _, relation := range prefix {
					inPrefix[relation] = true
				}
				for index, predicate := range predicates {
					other := predicate.LeftRelation
					if other == candidate {
						other = predicate.RightRelation
					} else if predicate.RightRelation == candidate {
						other = predicate.LeftRelation
					} else {
						continue
					}
					if inPrefix[other] {
						want = append(want, index)
					}
				}
				sort.Ints(got)
				sort.Ints(hybrid)
				sort.Ints(want)
				if len(hybrid) != len(want) {
					t.Fatalf("hybrid mismatch relations=%d dense=%v candidate=%d prefix=%v: got %v, want %v",
						relationCount, dense, candidate, prefix, hybrid, want)
				}
				for i := range want {
					if hybrid[i] != want[i] {
						t.Fatalf("hybrid mismatch relations=%d dense=%v candidate=%d prefix=%v: got %v, want %v",
							relationCount, dense, candidate, prefix, hybrid, want)
					}
				}
				if len(got) != len(want) {
					t.Fatalf("relations=%d dense=%v candidate=%d prefix=%v: got %v, want %v",
						relationCount, dense, candidate, prefix, got, want)
				}
				for i := range want {
					if got[i] != want[i] {
						t.Fatalf("relations=%d dense=%v candidate=%d prefix=%v: got %v, want %v",
							relationCount, dense, candidate, prefix, got, want)
					}
				}
			}
		}
	}
}

func BenchmarkJoinOrderConnectingPredicateCollection(b *testing.B) {
	for _, relationCount := range []int{6, 10, 12} {
		for _, dense := range []bool{false, true} {
			name := "relations_" + string(rune('0'+relationCount/10)) + string(rune('0'+relationCount%10))
			if dense {
				name += "/dense"
			} else {
				name += "/sparse"
			}
			relations, predicates := makeJoinOrderCompositeBenchmarkInput(relationCount, dense)
			_ = relations
			byPair := buildJoinOrderPredicatePairIndex(relationCount, predicates)
			adjacent := make([][]int, relationCount)
			for index, predicate := range predicates {
				adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], index)
				adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], index)
			}
			prefix := make([]int, 0, relationCount-1)
			for relation := 0; relation < relationCount-1; relation++ {
				prefix = append(prefix, relation)
			}
			candidate := relationCount-1
			b.Run(name+"/scan", func(b *testing.B) {
				result := make([]int, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					result = result[:0]
					for _, index := range adjacent[candidate] {
						predicate := predicates[index]
						other := predicate.LeftRelation
						if other == candidate {
							other = predicate.RightRelation
						}
						if other < relationCount-1 {
							result = append(result, index)
						}
					}
				}
				if len(result) == 0 {
					b.Fatal("empty connecting predicate result")
				}
			})
			b.Run(name+"/pair_index", func(b *testing.B) {
				result := make([]int, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					result = appendJoinOrderConnectingPredicates(result[:0], candidate, prefix, byPair)
				}
				if len(result) == 0 {
					b.Fatal("empty connecting predicate result")
				}
			})
			usePairIndex := shouldUseJoinOrderPredicatePairIndex(relationCount, predicates)
			b.Run(name+"/hybrid", func(b *testing.B) {
				result := make([]int, 0, len(predicates))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if usePairIndex {
						result = appendJoinOrderConnectingPredicates(result[:0], candidate, prefix, byPair)
					} else {
						result = appendJoinOrderConnectingPredicatesFromAdjacency(result[:0], candidate, prefix, adjacent, predicates)
					}
				}
				if len(result) == 0 {
					b.Fatal("empty connecting predicate result")
				}
			})
		}
	}
}

func TestJoinOrderPredicateCollectionDiagnostics(t *testing.T) {
	for _, dense := range []bool{false, true} {
		t.Run(map[bool]string{false: "sparse", true: "dense"}[dense], func(t *testing.T) {
			relations, predicates := makeJoinOrderCompositeBenchmarkInput(12, dense)
			diagnostics := &joinOrderFrontierDiagnostics{}
			_, err := optimizeInnerJoinOrderWithFrontierPolicyAndBudget(
				relations, predicates, nil, 0, nil, false, diagnostics, 0,
			)
			if err != nil {
				t.Fatalf("optimizeInnerJoinOrderWithFrontierPolicyAndBudget: %v", err)
			}
			if diagnostics.PredicatePairIndexBuilds != map[bool]int{false: 0, true: 1}[dense] {
				t.Fatalf("pair index builds = %d, dense=%v", diagnostics.PredicatePairIndexBuilds, dense)
			}
			if diagnostics.AdjacencyIndexBuilds != map[bool]int{false: 1, true: 0}[dense] {
				t.Fatalf("adjacency index builds = %d, dense=%v", diagnostics.AdjacencyIndexBuilds, dense)
			}
			if diagnostics.AdjacencyCollectionTransitions == 0 && !dense {
				t.Fatal("sparse graph did not record adjacency collection transitions")
			}
			if diagnostics.PairIndexCollectionTransitions == 0 && dense {
				t.Fatal("dense graph did not record pair-index collection transitions")
			}
			if diagnostics.ConnectingPredicatesCollected == 0 ||
				diagnostics.PredicatePriorityEvaluations == 0 ||
				diagnostics.CardinalityEstimateAttempts == 0 {
				t.Fatalf("missing transition work counters: %+v", diagnostics)
			}
			if diagnostics.PredicatePriorityEvaluations > diagnostics.ConnectingPredicatesCollected {
				t.Fatalf("priority evaluations exceed collected predicates: %+v", diagnostics)
			}
		})
	}
}

func makeJoinOrderPredicateDensityInput(relationCount, coveragePercent, parallelPredicates int) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	for i := range relations {
		relations[i] = JoinOrderRelation{Name: fmt.Sprintf("density_r%d", i), Rows: uint64(1000 + i*100)}
	}
	possiblePairs := relationCount * (relationCount - 1) / 2
	targetPairs := possiblePairs * coveragePercent / 100
	predicates := make([]JoinOrderPredicate, 0, targetPairs*parallelPredicates)
	added := 0
	for left := 0; left < relationCount && added < targetPairs; left++ {
		for right := left + 1; right < relationCount && added < targetPairs; right++ {
			for duplicate := 0; duplicate < parallelPredicates; duplicate++ {
				predicates = append(predicates, JoinOrderPredicate{
					LeftRelation: left, RightRelation: right,
					LeftKey: fmt.Sprintf("key_%d", duplicate),
					RightKey: fmt.Sprintf("key_%d", duplicate),
				})
			}
			added++
		}
	}
	return relations, predicates
}

func TestJoinOrderPredicatePairIndexDensityThresholdAndParallelEdges(t *testing.T) {
	for _, coverage := range []int{0, 25, 49, 50, 51, 75, 100} {
		for _, parallel := range []int{1, 4} {
			_, predicates := makeJoinOrderPredicateDensityInput(8, coverage, parallel)
			got := shouldUseJoinOrderPredicatePairIndex(8, predicates)
			want := coverage >= 50
			if got != want {
				t.Fatalf("coverage=%d%% parallel=%d: use pair index=%v, want %v", coverage, parallel, got, want)
			}
		}
	}
}

func BenchmarkJoinOrderPredicateDensityMatrix(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d", relationCount, coverage, parallel)
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				adjacent := make([][]int, relationCount)
				for index, predicate := range predicates {
					adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], index)
					adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], index)
				}
				prefix := make([]int, 0, relationCount-1)
				for relation := 1; relation < relationCount; relation++ {
					prefix = append(prefix, relation)
				}
				candidate := 0
				b.Run(name+"/adjacency", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						result = appendJoinOrderConnectingPredicatesFromAdjacency(result[:0], candidate, prefix, adjacent, predicates)
					}
					if len(result) == 0 { b.Fatal("empty result") }
				})
				b.Run(name+"/hybrid_setup_included", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if shouldUseJoinOrderPredicatePairIndex(relationCount, predicates) {
							index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
							result = appendJoinOrderConnectingPredicates(result[:0], candidate, prefix, index)
						} else {
							result = appendJoinOrderConnectingPredicatesFromAdjacency(result[:0], candidate, prefix, adjacent, predicates)
						}
					}
					if len(result) == 0 { b.Fatal("empty result") }
				})
			}
		}
	}
}

func TestJoinOrderPredicatePairIndexCSRLayout(t *testing.T) {
	_, predicates := makeJoinOrderPredicateDensityInput(6, 50, 3)
	index := buildJoinOrderPredicatePairIndex(6, predicates)
	if index.relationCount != 6 {
		t.Fatalf("relation count=%d, want 6", index.relationCount)
	}
	if got, want := len(index.offsets), 6*6+1; got != want {
		t.Fatalf("offset count=%d, want %d", got, want)
	}
	if got, want := len(index.predicateIDs), len(predicates)*2; got != want {
		t.Fatalf("predicate ID count=%d, want %d", got, want)
	}
	if index.offsets[0] != 0 || index.offsets[len(index.offsets)-1] != len(index.predicateIDs) {
		t.Fatalf("invalid CSR boundaries: first=%d last=%d IDs=%d",
			index.offsets[0], index.offsets[len(index.offsets)-1], len(index.predicateIDs))
	}
	for cell := 0; cell+1 < len(index.offsets); cell++ {
		if index.offsets[cell] > index.offsets[cell+1] {
			t.Fatalf("offsets are not monotonic at cell %d", cell)
		}
	}
	for left := 0; left < 6; left++ {
		for right := 0; right < 6; right++ {
			got := index.predicateIDs[index.offsets[left*6+right]:index.offsets[left*6+right+1]]
			reverse := index.predicateIDs[index.offsets[right*6+left]:index.offsets[right*6+left+1]]
			if len(got) != len(reverse) {
				t.Fatalf("pair %d-%d has asymmetric bucket sizes %d and %d", left, right, len(got), len(reverse))
			}
			for i := range got {
				if got[i] != reverse[i] {
					t.Fatalf("pair %d-%d bucket differs from reverse at %d: %d != %d", left, right, i, got[i], reverse[i])
				}
				predicate := predicates[got[i]]
				if !((predicate.LeftRelation == left && predicate.RightRelation == right) ||
					(predicate.LeftRelation == right && predicate.RightRelation == left)) {
					t.Fatalf("pair %d-%d contains unrelated predicate %d", left, right, got[i])
				}
			}
		}
	}
}

func BenchmarkJoinOrderPredicatePairIndexBuild(b *testing.B) {
	for _, relationCount := range []int{6, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d", relationCount, coverage, parallel)
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				b.Run(name+"/csr", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						joinOrderPredicatePairIndexBenchmarkSink = buildJoinOrderPredicatePairIndex(relationCount, predicates)
					}
				})
				b.Run(name+"/legacy", func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						index := make([][][]int, relationCount)
						for row := range index { index[row] = make([][]int, relationCount) }
						for predicateID, predicate := range predicates {
							index[predicate.LeftRelation][predicate.RightRelation] = append(index[predicate.LeftRelation][predicate.RightRelation], predicateID)
							index[predicate.RightRelation][predicate.LeftRelation] = append(index[predicate.RightRelation][predicate.LeftRelation], predicateID)
						}
						joinOrderLegacyPairIndexBenchmarkSink = index
					}
				})
			}
		}
	}
}

var (
	joinOrderPredicatePairIndexBenchmarkSink joinOrderPredicatePairIndex
	joinOrderLegacyPairIndexBenchmarkSink [][][]int
)

func TestJoinOrderPredicatePairIndexCSREmptyInput(t *testing.T) {
	index := buildJoinOrderPredicatePairIndex(12, nil)
	if len(index.offsets) != 12*12+1 {
		t.Fatalf("offset count=%d, want %d", len(index.offsets), 12*12+1)
	}
	if len(index.predicateIDs) != 0 {
		t.Fatalf("predicate IDs=%v, want empty", index.predicateIDs)
	}
	for cell, offset := range index.offsets {
		if offset != 0 {
			t.Fatalf("empty index offset[%d]=%d, want 0", cell, offset)
		}
	}
}

func TestJoinOrderPredicatePairIndexCSRPreservesInputOrder(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 1, LeftKey: "first", RightKey: "first"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "other", RightKey: "other"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "second", RightKey: "second"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "third", RightKey: "third"},
	}
	index := buildJoinOrderPredicatePairIndex(3, predicates)
	start, end := index.offsets[1], index.offsets[2]
	got := index.predicateIDs[start:end]
	if len(got) != 3 {
		t.Fatalf("pair bucket=%v, want three predicates", got)
	}
	for i, want := range []int{0, 2, 3} {
		if got[i] != want {
			t.Fatalf("pair bucket[%d]=%d, want %d", i, got[i], want)
		}
	}
}

func TestJoinOrderPredicatePairIndexCollectionOrder(t *testing.T) {
	predicates := []JoinOrderPredicate{
		{LeftRelation: 0, RightRelation: 2, LeftKey: "a", RightKey: "a"},
		{LeftRelation: 1, RightRelation: 2, LeftKey: "b", RightKey: "b"},
		{LeftRelation: 0, RightRelation: 3, LeftKey: "c", RightKey: "c"},
		{LeftRelation: 2, RightRelation: 0, LeftKey: "d", RightKey: "d"},
		{LeftRelation: 1, RightRelation: 3, LeftKey: "e", RightKey: "e"},
		{LeftRelation: 3, RightRelation: 2, LeftKey: "f", RightKey: "f"},
		{LeftRelation: 0, RightRelation: 1, LeftKey: "g", RightKey: "g"},
	}
	index := buildJoinOrderPredicatePairIndex(4, predicates)

	// Collection order is intentionally not global predicate order: it follows
	// the caller's prefix order, while each pair bucket preserves input order.
	for _, prefix := range [][]int{{0, 1, 3}, {3, 0, 1}, {1, 3, 0}} {
		got := appendJoinOrderConnectingPredicates(nil, 2, prefix, index)
		want := make([]int, 0, len(got))
		for _, existing := range prefix {
			for predicateID, predicate := range predicates {
				if (predicate.LeftRelation == 2 && predicate.RightRelation == existing) ||
					(predicate.RightRelation == 2 && predicate.LeftRelation == existing) {
					want = append(want, predicateID)
				}
			}
		}
		if len(got) != len(want) {
			t.Fatalf("prefix %v: got %v, want %v", prefix, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("prefix %v: got %v, want %v", prefix, got, want)
			}
		}
	}
}

func TestJoinOrderPredicatePairIndexDeterministicDifferential(t *testing.T) {
	// Exercise the CSR index against adjacency over reproducible graph variants.
	for relationCount := 2; relationCount <= 12; relationCount++ {
		for seed := 1; seed <= 40; seed++ {
			predicates := make([]JoinOrderPredicate, 0, relationCount*relationCount)
			for left := 0; left < relationCount; left++ {
				for right := left + 1; right < relationCount; right++ {
					v := (left*31 + right*17 + seed*13 + left*right*7) % 11
					if v < seed%5 { continue }
					parallel := 1 + (v+seed+left)%3
					for edge := 0; edge < parallel; edge++ {
						predicates = append(predicates, JoinOrderPredicate{
							LeftRelation: left, RightRelation: right,
							LeftKey: fmt.Sprintf("l_%d_%d_%d", left, right, edge),
							RightKey: fmt.Sprintf("r_%d_%d_%d", left, right, edge),
						})
					}
				}
			}
			if len(predicates) == 0 { continue }
			index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
			assertJoinOrderPredicatePairIndexValid(t, index, predicates)
			adjacent := make([][]int, relationCount)
			for predicateID, predicate := range predicates {
				adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], predicateID)
				adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], predicateID)
			}
			for candidate := 0; candidate < relationCount; candidate++ {
				prefix := make([]int, 0, relationCount-1)
				for offset := 1; offset < relationCount; offset++ {
					if seed%2 == 0 {
						prefix = append(prefix, (candidate-offset+relationCount)%relationCount)
					} else {
						prefix = append(prefix, (candidate+offset)%relationCount)
					}
				}
				got := appendJoinOrderConnectingPredicates(nil, candidate, prefix, index)
				want := appendJoinOrderConnectingPredicatesFromAdjacency(nil, candidate, prefix, adjacent, predicates)
				sort.Ints(got); sort.Ints(want)
				if len(got) != len(want) { t.Fatalf("relations=%d seed=%d candidate=%d: CSR count=%d adjacency count=%d", relationCount, seed, candidate, len(got), len(want)) }
				for i := range want {
					if got[i] != want[i] { t.Fatalf("relations=%d seed=%d candidate=%d: CSR=%v adjacency=%v", relationCount, seed, candidate, got, want) }
				}
			}
		}
	}
}

func assertJoinOrderPredicatePairIndexValid(t *testing.T, index joinOrderPredicatePairIndex, predicates []JoinOrderPredicate) {
	t.Helper()
	relationCount := index.relationCount
	if relationCount < 2 || relationCount > 12 { t.Fatalf("invalid relation count %d", relationCount) }
	if got, want := len(index.offsets), relationCount*relationCount+1; got != want { t.Fatalf("offset length=%d, want %d", got, want) }
	if index.offsets[0] != 0 { t.Fatalf("first offset=%d, want 0", index.offsets[0]) }
	if got, want := index.offsets[len(index.offsets)-1], len(index.predicateIDs); got != want { t.Fatalf("last offset=%d, predicate IDs=%d", got, want) }
	for i := 0; i+1 < len(index.offsets); i++ {
		if index.offsets[i] < 0 || index.offsets[i] > index.offsets[i+1] || index.offsets[i+1] > len(index.predicateIDs) { t.Fatalf("invalid offsets at %d: %v", i, index.offsets[i:i+2]) }
	}
	seen := make([]int, len(predicates))
	for left := 0; left < relationCount; left++ {
		for right := 0; right < relationCount; right++ {
			cell := left*relationCount+right
			for _, id := range index.predicateIDs[index.offsets[cell]:index.offsets[cell+1]] {
				if id < 0 || id >= len(predicates) { t.Fatalf("cell (%d,%d) contains out-of-range predicate ID %d", left, right, id) }
				p := predicates[id]
				if !((p.LeftRelation == left && p.RightRelation == right) || (p.LeftRelation == right && p.RightRelation == left)) { t.Fatalf("cell (%d,%d) contains unrelated predicate %d: %+v", left, right, id, p) }
				seen[id]++
			}
		}
	}
	for id, count := range seen { if count != 2 { t.Fatalf("predicate %d occurs %d times in CSR index, want 2", id, count) } }
}

func TestJoinOrderPredicatePairIndexDensityThresholdBoundary(t *testing.T) {
	for relationCount := 3; relationCount <= 12; relationCount++ {
		possiblePairs := relationCount * (relationCount - 1) / 2
		minimumPairs := (possiblePairs + 1) / 2
		for pairCount := 0; pairCount <= possiblePairs; pairCount++ {
			predicates := make([]JoinOrderPredicate, 0, pairCount)
			for left := 0; left < relationCount && len(predicates) < pairCount; left++ {
				for right := left + 1; right < relationCount && len(predicates) < pairCount; right++ {
					predicates = append(predicates, JoinOrderPredicate{LeftRelation: left, RightRelation: right, LeftKey: "k", RightKey: "k"})
				}
			}
			got := shouldUseJoinOrderPredicatePairIndex(relationCount, predicates)
			want := pairCount >= minimumPairs
			if got != want {
				t.Fatalf("relations=%d represented_pairs=%d/%d: selected=%v, want %v", relationCount, pairCount, possiblePairs, got, want)
			}
		}
	}
}

type joinOrderPredicateExpansionCase struct {
	candidate int
	prefix    []int
}

func makeJoinOrderPredicateExpansionCases(relationCount int) []joinOrderPredicateExpansionCase {
	cases := make([]joinOrderPredicateExpansionCase, 0, relationCount*3)
	lengths := make([]int, 0, 3)
	for _, candidateLength := range []int{2, (relationCount - 1) / 2, relationCount - 1} {
		if candidateLength < 1 { continue }
		duplicate := false
		for _, existingLength := range lengths { if existingLength == candidateLength { duplicate = true; break } }
		if !duplicate { lengths = append(lengths, candidateLength) }
	}
	for candidate := 0; candidate < relationCount; candidate++ {
		for _, prefixLength := range lengths {
			prefix := make([]int, 0, prefixLength)
			for offset := 1; offset <= prefixLength; offset++ {
				prefix = append(prefix, (candidate+offset)%relationCount)
			}
			cases = append(cases, joinOrderPredicateExpansionCase{
				candidate: candidate,
				prefix:    prefix,
			})
		}
	}
	return cases
}

func TestJoinOrderPredicatePairIndexExpansionCasesMatchAdjacency(t *testing.T) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
				adjacent := make([][]int, relationCount)
				for id, predicate := range predicates {
					adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], id)
					adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], id)
				}
				for _, expansion := range makeJoinOrderPredicateExpansionCases(relationCount) {
					got := appendJoinOrderConnectingPredicates(nil, expansion.candidate, expansion.prefix, index)
					want := appendJoinOrderConnectingPredicatesFromAdjacency(nil, expansion.candidate, expansion.prefix, adjacent, predicates)
					sort.Ints(got)
					sort.Ints(want)
					if len(got) != len(want) {
						t.Fatalf("relations=%d coverage=%d parallel=%d candidate=%d prefix=%v: CSR=%v adjacency=%v",
							relationCount, coverage, parallel, expansion.candidate, expansion.prefix, got, want)
					}
					for i := range want {
						if got[i] != want[i] {
							t.Fatalf("relations=%d coverage=%d parallel=%d candidate=%d prefix=%v: CSR=%v adjacency=%v",
								relationCount, coverage, parallel, expansion.candidate, expansion.prefix, got, want)
						}
					}
				}
			}
		}
	}
}

func BenchmarkJoinOrderPredicatePairIndexAmortized(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				adjacent := make([][]int, relationCount)
				for id, predicate := range predicates {
					adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], id)
					adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], id)
				}
				expansions := makeJoinOrderPredicateExpansionCases(relationCount)
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d/expansions_%02d",
					relationCount, coverage, parallel, len(expansions))
				b.Run(name+"/adjacency", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						for _, expansion := range expansions {
							result = appendJoinOrderConnectingPredicatesFromAdjacency(
								result[:0], expansion.candidate, expansion.prefix, adjacent, predicates)
						}
					}
					joinOrderPredicateCollectionRawBenchmarkSink = result
				})
				b.Run(name+"/csr_build_once", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
						for _, expansion := range expansions {
							result = appendJoinOrderConnectingPredicates(
								result[:0], expansion.candidate, expansion.prefix, index)
						}
						joinOrderPredicatePairIndexBenchmarkSink = index
					}
					joinOrderPredicateCollectionRawBenchmarkSink = result
				})
			}
		}
	}
}

var joinOrderPredicateCollectionRawBenchmarkSink []int


func TestJoinOrderPredicatePairIndexStorageAccounting(t *testing.T) {
	const intBytes = strconv.IntSize / 8
	for _, relationCount := range []int{3, 6, 8, 10, 12} {
		for _, parallel := range []int{1, 4, 16} {
			_, predicates := makeJoinOrderPredicateDensityInput(relationCount, 75, parallel)
			index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
			wantOffsets := relationCount*relationCount + 1
			wantIDs := len(predicates) * 2
			if len(index.offsets) != wantOffsets {
				t.Fatalf("relations=%d parallel=%d: offsets=%d, want %d", relationCount, parallel, len(index.offsets), wantOffsets)
			}
			if len(index.predicateIDs) != wantIDs {
				t.Fatalf("relations=%d parallel=%d: predicate IDs=%d, want %d", relationCount, parallel, len(index.predicateIDs), wantIDs)
			}
			gotPayloadBytes := (cap(index.offsets) + cap(index.predicateIDs)) * intBytes
			wantPayloadBytes := (wantOffsets + wantIDs) * intBytes
			if gotPayloadBytes != wantPayloadBytes {
				t.Fatalf("relations=%d parallel=%d: CSR payload=%d bytes, want %d",
					relationCount, parallel, gotPayloadBytes, wantPayloadBytes)
			}
		}
	}
}

func BenchmarkJoinOrderPredicatePairIndexStorage(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4, 16} {
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d", relationCount, coverage, parallel)
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						joinOrderPredicatePairIndexBenchmarkSink = buildJoinOrderPredicatePairIndex(relationCount, predicates)
					}
				})
			}
		}
	}
}

func BenchmarkOptimizeInnerJoinOrderPredicateDensity(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				relations, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d", relationCount, coverage, parallel)
				b.Run(name, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for iteration := 0; iteration < b.N; iteration++ {
						if _, err := OptimizeInnerJoinOrder(relations, predicates); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}


// BenchmarkJoinOrderPredicateIndexBuildAndCollect includes index construction
// in the timed region. Unlike the lookup-only microbenchmark, this measures
// the one-optimization-run cost paid by the hybrid dispatcher.
func BenchmarkJoinOrderPredicateIndexBuildAndCollect(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, coverage := range []int{25, 50, 75, 100} {
			for _, parallel := range []int{1, 4} {
				name := fmt.Sprintf("relations_%02d/coverage_%02d/parallel_%d", relationCount, coverage, parallel)
				_, predicates := makeJoinOrderPredicateDensityInput(relationCount, coverage, parallel)
				prefix := make([]int, 0, relationCount-1)
				for relation := 1; relation < relationCount; relation++ {
					prefix = append(prefix, relation)
				}
				candidate := 0

				b.Run(name+"/adjacency_build_and_collect", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						adjacent := make([][]int, relationCount)
						for predicateID, predicate := range predicates {
							adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], predicateID)
							adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], predicateID)
						}
						result = appendJoinOrderConnectingPredicatesFromAdjacency(
							result[:0], candidate, prefix, adjacent, predicates,
						)
					}
					joinOrderPredicateBuildAndCollectBenchmarkSink = result
				})

				b.Run(name+"/csr_build_and_collect", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
						result = appendJoinOrderConnectingPredicates(result[:0], candidate, prefix, index)
					}
					joinOrderPredicateBuildAndCollectBenchmarkSink = result
				})

				b.Run(name+"/hybrid_build_and_collect", func(b *testing.B) {
					result := make([]int, 0, len(predicates))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if shouldUseJoinOrderPredicatePairIndex(relationCount, predicates) {
							index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
							result = appendJoinOrderConnectingPredicates(result[:0], candidate, prefix, index)
						} else {
							adjacent := make([][]int, relationCount)
							for predicateID, predicate := range predicates {
								adjacent[predicate.LeftRelation] = append(adjacent[predicate.LeftRelation], predicateID)
								adjacent[predicate.RightRelation] = append(adjacent[predicate.RightRelation], predicateID)
							}
							result = appendJoinOrderConnectingPredicatesFromAdjacency(
								result[:0], candidate, prefix, adjacent, predicates,
							)
						}
					}
					joinOrderPredicateBuildAndCollectBenchmarkSink = result
				})
			}
		}
	}
}

var joinOrderPredicateBuildAndCollectBenchmarkSink []int


func TestJoinOrderPredicatePairIndexCollectionReusesPreallocatedScratch(t *testing.T) {
	const relationCount = 12
	_, predicates := makeJoinOrderPredicateDensityInput(relationCount, 100, 4)
	index := buildJoinOrderPredicatePairIndex(relationCount, predicates)
	prefix := make([]int, 0, relationCount-1)
	for relation := 1; relation < relationCount; relation++ { prefix = append(prefix, relation) }
	wantCount := 0
	for _, existing := range prefix {
		cell := existing
		wantCount += index.offsets[cell+1] - index.offsets[cell]
	}
	scratch := make([]int, 2, 2+wantCount)
	allocations := testing.AllocsPerRun(100, func() {
		scratch = appendJoinOrderConnectingPredicates(scratch[:2], 0, prefix, index)
	})
	if allocations != 0 { t.Fatalf("preallocated CSR collection allocated %.2f objects/op, want 0", allocations) }
	if len(scratch) != 2+wantCount || scratch[0] != 0 || scratch[1] != 0 {
		t.Fatalf("unexpected append result: len=%d prefix=%v", len(scratch), scratch[:2])
	}
}

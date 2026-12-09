package runtime

import (
	"sort"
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

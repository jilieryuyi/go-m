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
			for candidate := 0; candidate < relationCount; candidate++ {
				prefix := make([]int, 0, relationCount-1)
				for relation := 0; relation < relationCount; relation++ {
					if relation != candidate && (relation*3+candidate)%4 != 0 {
						prefix = append(prefix, relation)
					}
				}
				got := appendJoinOrderConnectingPredicates(nil, candidate, prefix, byPair)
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
				sort.Ints(want)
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
		}
	}
}

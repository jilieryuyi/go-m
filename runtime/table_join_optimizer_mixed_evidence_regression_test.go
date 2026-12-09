package runtime

import (
	"fmt"
	"reflect"
	"testing"
)

func joinOptimizerMixedEvidenceFixture(relationCount int, topology string) ([]JoinOrderRelation, []JoinOrderPredicate) {
	relations := make([]JoinOrderRelation, relationCount)
	for index := range relations {
		key := fmt.Sprintf("k%d", index%3)
		relation := JoinOrderRelation{
			Name: fmt.Sprintf("mixed_%02d", index),
			Rows: uint64(500 + (index*index*137)%5000),
			DistinctKeys: map[string]uint64{key: uint64(20 + (index*29)%400)},
		}
		// Introduce skew evidence at staggered relation positions. This gives
		// the optimizer mixed NDV-only and histogram-capable inputs.
		if index%3 != 0 {
			relation.MaxKeyFrequency = map[string]uint64{key: uint64(2 + index%11)}
		}
		if index%4 == 2 {
			relation.KeyFrequencyHistogram = map[string][]uint64{
				key: {uint64(3 + index%7), uint64(2 + index%5), 1},
			}
		}
		relations[index] = relation
	}
	predicates := make([]JoinOrderPredicate, 0, relationCount*2)
	add := func(left, right int) {
		leftKey := fmt.Sprintf("k%d", left%3)
		rightKey := fmt.Sprintf("k%d", right%3)
		predicates = append(predicates, JoinOrderPredicate{
			LeftRelation: left, RightRelation: right,
			LeftKey: leftKey, RightKey: rightKey,
		})
	}
	switch topology {
	case "chain":
		for index := 1; index < relationCount; index++ { add(index-1, index) }
	case "star":
		for index := 1; index < relationCount; index++ { add(0, index) }
	case "dense":
		for left := 0; left < relationCount; left++ {
			for right := left + 1; right < relationCount; right++ { add(left, right) }
		}
	}
	return relations, predicates
}

func assertJoinOptimizerPlanStable(t *testing.T, first, second JoinOrderPlan) {
	t.Helper()
	if !reflect.DeepEqual(first.RelationOrder, second.RelationOrder) {
		t.Fatalf("relation order changed: %v vs %v", first.RelationOrder, second.RelationOrder)
	}
	if first.EstimatedWork != second.EstimatedWork {
		t.Fatalf("estimated work changed: %d vs %d", first.EstimatedWork, second.EstimatedWork)
	}
	if !reflect.DeepEqual(first.EstimatedRowsAfterStep, second.EstimatedRowsAfterStep) {
		t.Fatalf("estimated rows changed: %v vs %v", first.EstimatedRowsAfterStep, second.EstimatedRowsAfterStep)
	}
	if !reflect.DeepEqual(first.CardinalityEvidenceAfterStep, second.CardinalityEvidenceAfterStep) {
		t.Fatalf("cardinality evidence changed: %v vs %v", first.CardinalityEvidenceAfterStep, second.CardinalityEvidenceAfterStep)
	}
	if !reflect.DeepEqual(first.EstimatedJoinSkewRatioAfterStep, second.EstimatedJoinSkewRatioAfterStep) {
		t.Fatalf("skew ratios changed: %v vs %v", first.EstimatedJoinSkewRatioAfterStep, second.EstimatedJoinSkewRatioAfterStep)
	}
}

func TestJoinOptimizerMixedEvidencePlanDeterministic(t *testing.T) {
	for _, relationCount := range []int{5, 7, 9} {
		for _, topology := range []string{"chain", "star", "dense"} {
			t.Run(fmt.Sprintf("relations_%02d/%s", relationCount, topology), func(t *testing.T) {
				relations, predicates := joinOptimizerMixedEvidenceFixture(relationCount, topology)
				first, err := OptimizeInnerJoinOrder(relations, predicates)
				if err != nil { t.Fatalf("first optimize: %v", err) }
				for repeat := 0; repeat < 4; repeat++ {
					next, optimizeErr := OptimizeInnerJoinOrder(relations, predicates)
					if optimizeErr != nil { t.Fatalf("repeat %d: %v", repeat, optimizeErr) }
					assertJoinOptimizerPlanStable(t, first, next)
				}
				if len(first.RelationOrder) != relationCount {
					t.Fatalf("incomplete plan: got %v", first.RelationOrder)
				}
				seen := make(map[int]bool, relationCount)
				for _, relation := range first.RelationOrder {
					if relation < 0 || relation >= relationCount || seen[relation] {
						t.Fatalf("invalid relation permutation: %v", first.RelationOrder)
					}
					seen[relation] = true
				}
			})
		}
	}
}

func TestJoinOptimizerMixedEvidencePredicatePermutationStable(t *testing.T) {
	for _, topology := range []string{"chain", "star", "dense"} {
		relations, predicates := joinOptimizerMixedEvidenceFixture(8, topology)
		want, err := OptimizeInnerJoinOrder(relations, predicates)
		if err != nil { t.Fatalf("%s baseline: %v", topology, err) }
		permuted := append([]JoinOrderPredicate(nil), predicates...)
		for left, right := 0, len(permuted)-1; left < right; left, right = left+1, right-1 {
			permuted[left], permuted[right] = permuted[right], permuted[left]
		}
		got, err := OptimizeInnerJoinOrder(relations, permuted)
		if err != nil { t.Fatalf("%s permuted: %v", topology, err) }
		if !reflect.DeepEqual(want.RelationOrder, got.RelationOrder) ||
			want.EstimatedWork != got.EstimatedWork ||
			!reflect.DeepEqual(want.EstimatedRowsAfterStep, got.EstimatedRowsAfterStep) {
			t.Fatalf("%s predicate order changed plan: baseline=%+v permuted=%+v", topology, want, got)
		}
	}
}

func BenchmarkJoinOptimizerMixedEvidenceEndToEnd(b *testing.B) {
	for _, relationCount := range []int{6, 8, 10, 12} {
		for _, topology := range []string{"chain", "star", "dense"} {
			name := fmt.Sprintf("relations_%02d/%s", relationCount, topology)
			b.Run(name, func(b *testing.B) {
				relations, predicates := joinOptimizerMixedEvidenceFixture(relationCount, topology)
				b.ReportAllocs()
				b.ResetTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					plan, err := OptimizeInnerJoinOrder(relations, predicates)
					if err != nil { b.Fatal(err) }
					if len(plan.RelationOrder) != relationCount { b.Fatal("incomplete join order") }
				}
			})
		}
	}
}
